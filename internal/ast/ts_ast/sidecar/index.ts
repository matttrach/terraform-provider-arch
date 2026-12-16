/**
 * Copyright matttrach 2026
 */

import {
  DiagnosticCategory,
  ExpressionStatement,
  Node,
  Project,
  SourceFile,
  SyntaxKind,
  ts,
} from "ts-morph";
import * as fs from "fs";
import * as path from "path";
import * as readline from "readline";

const project = new Project({
  manipulationSettings: {
    useTrailingCommas: true,
  },
});

// defaultCompilerOptions type-check a target that has no tsconfig.json of its own.
const defaultCompilerOptions: ts.CompilerOptions = {
  strict: true,
  noEmit: true,
  skipLibCheck: true,
  target: ts.ScriptTarget.ES2022,
  module: ts.ModuleKind.ESNext,
  moduleResolution: ts.ModuleResolutionKind.Bundler,
  // Generated value imports carry a .ts extension so Node's type stripping can run them.
  allowImportingTsExtensions: true,
};

// testGlobals declares the describe/it globals generated specs call, for targets without a tsconfig.json.
// A target with its own tsconfig.json brings its test runner's types instead.
const testGlobals = `declare function describe(name: string, fn: () => void | Promise<void>): void;
declare function it(name: string, fn: () => void | Promise<void>): void;
`;

// missingTypesPackage is TS2688, "Cannot find type definition file", which a tsconfig.json listing
// a types package reports until the project's dependencies are installed.
const missingTypesPackage = 2688;

function ensureFile(filePath: string) {
  if (!fs.existsSync(filePath)) {
    fs.writeFileSync(filePath, "");
  }
  let sourceFile = project.getSourceFile(filePath);
  if (!sourceFile) {
    sourceFile = project.addSourceFileAtPath(filePath);
  } else {
    sourceFile.refreshFromFileSystemSync();
  }
  return sourceFile;
}

// existingFile loads filePath fresh from disk, or returns undefined (without creating it) when it is missing.
function existingFile(filePath: string): SourceFile | undefined {
  if (!fs.existsSync(filePath)) {
    const stale = project.getSourceFile(filePath);
    if (stale) {
      project.removeSourceFile(stale);
    }
    return undefined;
  }
  return ensureFile(filePath);
}

// describeTitle returns X for a top-level `describe("X", …)` statement.
function describeTitle(stmt: ExpressionStatement): string | undefined {
  const expr = stmt.getExpression();
  if (
    !Node.isCallExpression(expr) ||
    expr.getExpression().getText() !== "describe"
  ) {
    return undefined;
  }
  const [title] = expr.getArguments();
  if (
    title &&
    (Node.isStringLiteral(title) || Node.isNoSubstitutionTemplateLiteral(title))
  ) {
    return title.getLiteralValue();
  }
  return undefined;
}

// ownedNodes returns the top-level statements (or variable declarations) owned by symbol:
// the class, interface, function, type alias, enum or variable named symbol, or a describe("symbol") call;
// main also owns the `if (import.meta.main)` guard that runs a generated entry.
function ownedNodes(sourceFile: SourceFile, symbol: string): Node[] {
  const owned: Node[] = [];
  for (const stmt of sourceFile.getStatements()) {
    if (
      Node.isClassDeclaration(stmt) ||
      Node.isInterfaceDeclaration(stmt) ||
      Node.isFunctionDeclaration(stmt) ||
      Node.isTypeAliasDeclaration(stmt) ||
      Node.isEnumDeclaration(stmt)
    ) {
      if (stmt.getName() === symbol) {
        owned.push(stmt);
      }
    } else if (Node.isVariableStatement(stmt)) {
      const decls = stmt.getDeclarations();
      const matching = decls.filter((d) => d.getName() === symbol);
      if (matching.length > 0) {
        owned.push(...(decls.length === 1 ? [stmt] : matching));
      }
    } else if (Node.isExpressionStatement(stmt)) {
      if (describeTitle(stmt) === symbol) {
        owned.push(stmt);
      }
    } else if (Node.isIfStatement(stmt)) {
      // The `if (import.meta.main) { … }` guard that runs a generated entry belongs to main.
      if (
        symbol === "main" &&
        stmt.getExpression().getText() === "import.meta.main"
      ) {
        owned.push(stmt);
      }
    }
  }
  return owned;
}

// isEmpty reports whether the file holds nothing but imports.
function isEmpty(sourceFile: SourceFile): boolean {
  return sourceFile.getStatements().every((s) => Node.isImportDeclaration(s));
}

// referencedNames returns the text of every identifier outside the file's import declarations.
function referencedNames(sourceFile: SourceFile): Set<string> {
  const names = new Set<string>();
  for (const id of sourceFile.getDescendantsOfKind(SyntaxKind.Identifier)) {
    if (!id.getFirstAncestorByKind(SyntaxKind.ImportDeclaration)) {
      names.add(id.getText());
    }
  }
  return names;
}

// pruneImports removes the import bindings that were referenced in `before` but no longer are,
// and import declarations left without bindings. Imports that were already unused, and
// side-effect imports, are not ours to remove and stay.
function pruneImports(sourceFile: SourceFile, before: Set<string>) {
  const after = referencedNames(sourceFile);
  const stale = (name: string) => before.has(name) && !after.has(name);
  for (const decl of sourceFile.getImportDeclarations()) {
    const defaultImport = decl.getDefaultImport()?.getText();
    const namespaceImport = decl.getNamespaceImport()?.getText();
    const named = decl.getNamedImports();
    const bindings = [
      defaultImport,
      namespaceImport,
      ...named.map((n) => (n.getAliasNode() ?? n.getNameNode()).getText()),
    ].filter((b): b is string => b !== undefined);
    const staleBindings = bindings.filter(stale);
    if (staleBindings.length === 0) {
      continue;
    }
    if (staleBindings.length === bindings.length) {
      decl.remove();
      continue;
    }
    for (const spec of named) {
      if (stale((spec.getAliasNode() ?? spec.getNameNode()).getText())) {
        spec.remove();
      }
    }
    if (defaultImport !== undefined && stale(defaultImport)) {
      decl.removeDefaultImport();
    }
  }
}

// portSpecifier is the module specifier of a port imported from application/ or adapters/: the
// target's own domain/<domain>/<Port> module, or the same layout inside the npm package `module`
// when the port lives in another repository.
function portSpecifier(
  module: string | undefined,
  domain: string,
  port: string,
): string {
  return module
    ? `${module}/domain/${domain}/${port}`
    : `../domain/${domain}/${port}`;
}

// ensureTypeImport adds `import type { name } from "moduleSpecifier"`, or adds name to an
// existing import from that module, unless it is already imported.
function ensureTypeImport(
  sourceFile: SourceFile,
  name: string,
  moduleSpecifier: string,
) {
  const importDecl = sourceFile.getImportDeclaration(
    (d) => d.getModuleSpecifierValue() === moduleSpecifier,
  );
  if (!importDecl) {
    sourceFile.addImportDeclaration({
      isTypeOnly: true,
      namedImports: [name],
      moduleSpecifier,
    });
  } else if (!importDecl.getNamedImports().some((n) => n.getName() === name)) {
    importDecl.addNamedImport(name);
  }
}

// ensureValueImport adds `import { name } from "moduleSpecifier"`, or adds name to an existing
// value import from that module, unless it is already imported.
function ensureValueImport(
  sourceFile: SourceFile,
  name: string,
  moduleSpecifier: string,
) {
  const importDecl = sourceFile.getImportDeclaration(
    (d) => d.getModuleSpecifierValue() === moduleSpecifier && !d.isTypeOnly(),
  );
  if (!importDecl) {
    sourceFile.addImportDeclaration({ namedImports: [name], moduleSpecifier });
  } else if (!importDecl.getNamedImports().some((n) => n.getName() === name)) {
    importDecl.addNamedImport(name);
  }
}

// domReference is the directive that gives a file the DOM's types, whatever the target's tsconfig.json.
const domReference = '/// <reference lib="dom" />';

// setDomReference puts domReference at the top of the file, or removes it.
function setDomReference(sourceFile: SourceFile, dom: boolean) {
  const text = sourceFile.getFullText();
  const lines = text.split("\n");
  const kept = lines.filter((line) => line.trim() !== domReference);
  const rest = kept.join("\n");
  const want = dom ? domReference + "\n" + rest : rest;
  if (want !== text) {
    sourceFile.replaceWithText(want);
  }
}

// lowerFirst turns a type name into the matching property name: IssueRefund -> issueRefund.
function lowerFirst(name: string): string {
  return name.charAt(0).toLowerCase() + name.slice(1);
}

// formatDiagnostic renders a diagnostic like tsc: "<file>:<line>:<col> - error TS<code>: <message>".
function formatDiagnostic(
  dir: string,
  diagnostic: ReturnType<Project["getPreEmitDiagnostics"]>[number],
): string {
  const message = ts.flattenDiagnosticMessageText(
    diagnostic.compilerObject.messageText,
    "\n",
  );
  const code = `error TS${diagnostic.getCode()}: ${message}`;
  const sourceFile = diagnostic.getSourceFile();
  const start = diagnostic.getStart();
  if (!sourceFile || start === undefined) {
    return code;
  }
  const rel = path
    .relative(dir, sourceFile.getFilePath())
    .split(path.sep)
    .join("/");
  const { line, column } = sourceFile.getLineAndColumnAtPos(start);
  return `${rel}:${line}:${column} - ${code}`;
}

const handlers: Record<string, (params: any) => Promise<any> | any> = {
  LocateSymbol: (params: { filePath: string; symbol: string }) => {
    const sourceFile = existingFile(params.filePath);
    const owned = sourceFile ? ownedNodes(sourceFile, params.symbol) : [];
    if (owned.length === 0) {
      return { found: false, start: 0, end: 0 };
    }
    // If the owned statements are not contiguous, the span covers everything between them.
    const start = Math.min(...owned.map((n) => n.getStartLineNumber(true)));
    const end = Math.max(...owned.map((n) => n.getEndLineNumber()));
    return { found: true, start, end };
  },

  RemoveSymbol: (params: { filePath: string; symbol: string }) => {
    const sourceFile = existingFile(params.filePath);
    const owned = sourceFile ? ownedNodes(sourceFile, params.symbol) : [];
    if (!sourceFile || owned.length === 0) {
      return { removed: false, empty: false };
    }
    const before = referencedNames(sourceFile);
    // Remove from the bottom up so earlier positions stay valid.
    for (const node of owned.reverse()) {
      (node as any).remove();
    }
    pruneImports(sourceFile, before);
    sourceFile.saveSync();
    return { removed: true, empty: isEmpty(sourceFile) };
  },

  GenerateUseCase: (params: {
    filePath: string;
    uc: any;
    execute?: string;
  }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name, Domain, Module, Dependencies } = params.uc;

    let classDecl = sourceFile.getClass(Name);
    if (!classDecl) {
      classDecl = sourceFile.addClass({
        name: Name,
        isExported: true,
      });
    }

    const ctor = classDecl.getConstructors()[0] || classDecl.addConstructor();

    for (const [depName, dep] of Object.entries(Dependencies || {})) {
      const portName = (dep as any).Port;
      // Add dependency injection via constructor
      if (!ctor.getParameter(depName)) {
        ctor.addParameter({
          name: depName,
          type: portName,
          isReadonly: true,
          scope: "private" as any,
        });
      }

      // Use cases live in application/, beside domain/<domain>/<Port>.ts, unless the ports are owned
      // by another package (Module). The import is type-only, so it is erased at runtime and needs no
      // file extension.
      ensureTypeImport(
        sourceFile,
        portName,
        portSpecifier(Module, Domain, portName),
      );
    }

    // The execute method is rendered by the provider; it is added after the constructor.
    if (params.execute && !classDecl.getMethod("execute")) {
      classDecl.addMember(params.execute);
    }

    sourceFile.saveSync();
    return { success: true };
  },

  // GenerateCompositionRoot wires adapters into use cases: an exported <Name> interface with one
  // property per use case, and an exported create<Name>() that constructs each use case with its
  // bound adapters. Constructor arguments are ordered by dependency name, matching the use case
  // constructor parameters. The composition root lives in app/, beside application/ and adapters/.
  // These are value imports, which Node's type stripping only resolves with a .ts extension.
  // An entry, rendered by the provider, adds its exported function (main, with the guard that runs
  // it, handler, or mount) unless the function named symbol exists; it imports the named types of
  // the use case it runs, and the adapters it constructs itself (such as one that verifies tokens).
  // A browser entry (dom) starts the file with a reference to the DOM's types; other files lose it.
  GenerateCompositionRoot: (params: {
    filePath: string;
    root: any;
    entry?: {
      source: string;
      useCase: string;
      imports: string[] | null;
      adapters?: string[] | null;
      symbol: string;
      dom?: boolean;
    };
  }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name } = params.root;
    const useCases: {
      Name: string;
      Bindings: Record<string, string> | null;
    }[] = params.root.UseCases || [];

    const entries: string[] = [];
    for (const uc of useCases) {
      const bindings = uc.Bindings || {};
      const args = Object.keys(bindings)
        .sort()
        .map((depName) => bindings[depName]);
      for (const adapter of args) {
        ensureValueImport(sourceFile, adapter, `../adapters/${adapter}.ts`);
      }
      ensureValueImport(sourceFile, uc.Name, `../application/${uc.Name}.ts`);
      entries.push(
        `    ${lowerFirst(uc.Name)}: new ${uc.Name}(${args.map((a) => `new ${a}()`).join(", ")}),`,
      );
    }

    if (!sourceFile.getInterface(Name)) {
      sourceFile.addInterface({
        name: Name,
        isExported: true,
        properties: useCases.map((uc) => ({
          name: lowerFirst(uc.Name),
          type: uc.Name,
        })),
      });
    }
    const factory = `create${Name}`;
    if (!sourceFile.getFunction(factory)) {
      sourceFile.addFunction({
        name: factory,
        isExported: true,
        returnType: Name,
        statements:
          entries.length === 0
            ? "return {};"
            : `return {\n${entries.join("\n")}\n};`,
      });
    }

    const entry = params.entry;
    if (entry && !sourceFile.getFunction(entry.symbol)) {
      for (const name of entry.imports || []) {
        ensureValueImport(
          sourceFile,
          name,
          `../application/${entry.useCase}.ts`,
        );
      }
      for (const adapter of entry.adapters || []) {
        ensureValueImport(sourceFile, adapter, `../adapters/${adapter}.ts`);
      }
      sourceFile.addStatements(entry.source);
    }
    setDomReference(sourceFile, entry?.dom === true);

    sourceFile.saveSync();
    return { success: true };
  },

  // DescribeExecute reports whether the class has an execute method, whether that method takes an
  // input and returns an output (anything but Promise<void>), and the instance properties of the
  // <className>Input class in the same file, in order.
  DescribeExecute: (params: { filePath: string; className: string }) => {
    const sourceFile = existingFile(params.filePath);
    const method = sourceFile?.getClass(params.className)?.getMethod("execute");
    if (!sourceFile || !method) {
      return { found: false, hasInput: false, hasOutput: false, inputs: [] };
    }
    const returns = method.getReturnTypeNode()?.getText() ?? "";
    const input = sourceFile.getClass(params.className + "Input");
    return {
      found: true,
      hasInput: method.getParameters().length > 0,
      hasOutput: returns !== "Promise<void>" && returns !== "void",
      inputs: (input?.getProperties() ?? [])
        .filter((p) => !p.isStatic())
        .map((p) => p.getName()),
    };
  },

  // DescribeAdapter reports whether the file declares the class, the modules the file imports at
  // run time (not type-only), and whether the class has a static environment property, naming the
  // environment variables it reads.
  DescribeAdapter: (params: { filePath: string; className: string }) => {
    const sourceFile = existingFile(params.filePath);
    const classDecl = sourceFile?.getClass(params.className);
    if (!sourceFile || !classDecl) {
      return { found: false, imports: [], environment: false };
    }
    const imports = sourceFile
      .getImportDeclarations()
      .filter((d) => !d.isTypeOnly())
      .map((d) => d.getModuleSpecifierValue());
    return {
      found: true,
      imports,
      environment: classDecl.getStaticProperty("environment") !== undefined,
    };
  },

  GenerateUseCaseTest: (params: {
    filePath: string;
    uc: any;
    scenarios: any[];
  }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name } = params.uc;
    const scenarios = params.scenarios || [];

    // Find this use case's describe block by its title, or add it.
    const findDescribe = () =>
      sourceFile
        .getStatements()
        .find(
          (s) => Node.isExpressionStatement(s) && describeTitle(s) === Name,
        ) as ExpressionStatement | undefined;

    if (!findDescribe()) {
      sourceFile.addStatements(
        `describe(${JSON.stringify(Name)}, () => {\n});\n`,
      );
    }

    const describeCall = findDescribe()?.getExpressionIfKind(
      SyntaxKind.CallExpression,
    );
    const arrowFunc = describeCall?.getArguments()[1];
    if (
      arrowFunc &&
      (Node.isArrowFunction(arrowFunc) || Node.isFunctionExpression(arrowFunc))
    ) {
      for (const scenario of scenarios) {
        const testName = JSON.stringify(scenario.ID);
        const testBody = `it(${testName}, () => {
    const when: Record<string, string> = ${JSON.stringify(scenario.When || {})};
    const then: Record<string, string> = ${JSON.stringify(scenario.Then || {})};
    // Assert logic goes here
    if (then.expect_success) {
        console.log("Asserting", then.expect_success);
    }
});`;
        // Very naive insertion for MVP
        const existingText = arrowFunc.getText();
        if (!existingText.includes(testName)) {
          const block = (arrowFunc as any).getBody();
          block.addStatements(testBody);
        }
      }
    }

    sourceFile.saveSync();
    return { success: true };
  },

  // AppendStatements adds top-level statements rendered by the provider to the end of the file, and
  // the value and type-only imports they need. Existing statements are left alone, so callers remove
  // the symbol first.
  AppendStatements: (params: {
    filePath: string;
    statements: string;
    valueImports: { name: string; moduleSpecifier: string }[];
    typeImports?: { name: string; moduleSpecifier: string }[];
  }) => {
    const sourceFile = ensureFile(params.filePath);
    for (const imp of params.valueImports || []) {
      ensureValueImport(sourceFile, imp.name, imp.moduleSpecifier);
    }
    for (const imp of params.typeImports || []) {
      ensureTypeImport(sourceFile, imp.name, imp.moduleSpecifier);
    }
    // A blank line separates the statements from what the file already holds.
    const text = sourceFile.getFullText();
    const separator =
      text.trim() === "" || text.endsWith("\n\n")
        ? ""
        : text.endsWith("\n")
          ? "\n"
          : "\n\n";
    sourceFile.replaceWithText(text + separator + params.statements);
    sourceFile.saveSync();
    return { success: true };
  },

  // TypeCheck type-checks the TypeScript project in dir and returns its errors, formatted like tsc.
  // The target's tsconfig.json is used when there is one; otherwise strict defaults check every .ts
  // file outside node_modules. Only errors in files under the given layers (and errors with no file,
  // such as a bad tsconfig.json) are reported, because the rest of the target is not ours. A listed
  // types package that is not installed yet (TS2688) is not reported either: code that uses it
  // fails in its own file instead.
  TypeCheck: (params: { dir: string; layers: string[] }) => {
    const dir = path.resolve(params.dir);
    const tsconfig = path.join(dir, "tsconfig.json");
    let checker: Project;
    if (fs.existsSync(tsconfig)) {
      checker = new Project({ tsConfigFilePath: tsconfig });
    } else {
      checker = new Project({ compilerOptions: defaultCompilerOptions });
      checker.addSourceFilesAtPaths([
        path.join(dir, "**/*.ts"),
        "!" + path.join(dir, "**/node_modules/**"),
      ]);
      checker.createSourceFile(
        path.join(dir, "__arch_test_globals__.d.ts"),
        testGlobals,
        { overwrite: true },
      );
    }

    const inLayers = (filePath: string) => {
      const rel = path.relative(dir, filePath);
      return params.layers.some(
        (layer) => rel === layer || rel.startsWith(layer + path.sep),
      );
    };
    const diagnostics = checker
      .getPreEmitDiagnostics()
      .filter((d) => d.getCategory() === DiagnosticCategory.Error)
      .filter((d) => {
        const sourceFile = d.getSourceFile();
        if (!sourceFile) {
          return d.getCode() !== missingTypesPackage;
        }
        return inLayers(sourceFile.getFilePath());
      })
      .map((d) => formatDiagnostic(dir, d));
    return { diagnostics };
  },

  // Imports returns, for each file, the module specifiers it imports or re-exports, including
  // type-only imports, dynamic import() and require() calls, in source order. Comments and
  // strings are skipped because the files are scanned by the TypeScript preprocessor.
  Imports: (params: { files: string[] }) => {
    const imports: Record<string, string[]> = {};
    for (const file of params.files) {
      const info = ts.preProcessFile(fs.readFileSync(file, "utf8"), true, true);
      imports[file] = info.importedFiles.map((f) => f.fileName);
    }
    return { imports };
  },
};

function tsMorphScopeToScope(s: string) {
  switch (s) {
    case "private":
      return 2; // ts.SyntaxKind.PrivateKeyword
    case "protected":
      return 3;
    case "public":
      return 1;
    default:
      return undefined;
  }
}

// JSON-RPC via stdio
const rl = readline.createInterface({
  input: process.stdin,
  output: process.stdout,
  terminal: false,
});

rl.on("line", async (line) => {
  if (!line.trim()) return;
  // id is declared outside the try so the error response can still echo it.
  let id: unknown = null;
  try {
    const req = JSON.parse(line);
    id = req.id;
    const handler = handlers[req.method];
    if (handler) {
      const result = await handler(req.params);
      console.log(JSON.stringify({ jsonrpc: "2.0", id, result }));
    } else {
      console.log(
        JSON.stringify({
          jsonrpc: "2.0",
          id,
          error: { code: -32601, message: "Method not found" },
        }),
      );
    }
  } catch (err: any) {
    console.log(
      JSON.stringify({
        jsonrpc: "2.0",
        id,
        error: { code: -32603, message: err.message, stack: err.stack },
      }),
    );
  }
});
