/**
 * Copyright (c) matttrach
 */

import { ExpressionStatement, Node, Project, SourceFile, SyntaxKind } from "ts-morph";
import * as fs from "fs";
import * as path from "path";
import * as readline from "readline";

const project = new Project({
  manipulationSettings: {
    useTrailingCommas: true,
  },
});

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
  if (!Node.isCallExpression(expr) || expr.getExpression().getText() !== "describe") {
    return undefined;
  }
  const [title] = expr.getArguments();
  if (title && (Node.isStringLiteral(title) || Node.isNoSubstitutionTemplateLiteral(title))) {
    return title.getLiteralValue();
  }
  return undefined;
}

// ownedNodes returns the top-level statements (or variable declarations) owned by symbol:
// the class, interface, function, type alias, enum or variable named symbol, or a describe("symbol") call.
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
    }
  }
  return owned;
}

// isEmpty reports whether the file holds nothing but imports.
function isEmpty(sourceFile: SourceFile): boolean {
  return sourceFile.getStatements().every((s) => Node.isImportDeclaration(s));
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
    // Remove from the bottom up so earlier positions stay valid.
    for (const node of owned.reverse()) {
      (node as any).remove();
    }
    sourceFile.saveSync();
    return { removed: true, empty: isEmpty(sourceFile) };
  },

  GenerateEntity: (params: { filePath: string; entity: any }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name: name, Domain: domain } = params.entity;

    let classDecl = sourceFile.getClass(name);
    if (!classDecl) {
      classDecl = sourceFile.addClass({
        name,
        isExported: true,
      });
    }

    if (!classDecl.getProperty("id")) {
      classDecl.addProperty({
        name: "id",
        type: "string",
      });
    }

    sourceFile.saveSync();
    return { success: true };
  },

  GeneratePort: (params: { filePath: string; port: any }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name: name } = params.port;

    // Method signatures are not modelled yet, so a port is an empty interface.
    if (!sourceFile.getInterface(name)) {
      sourceFile.addInterface({
        name,
        isExported: true,
      });
    }

    sourceFile.saveSync();
    return { success: true };
  },

  GenerateUseCase: (params: { filePath: string; uc: any }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name, Dependencies } = params.uc;

    // In TS, we probably need an import for the domain interfaces. For MVP, we mock it or import from domain layer.
    // e.g., import { Port } from "../../domain/refunds";
    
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
    }

    sourceFile.saveSync();
    return { success: true };
  },

  GenerateUseCaseTest: (params: { filePath: string; uc: any; scenarios: any[] }) => {
    const sourceFile = ensureFile(params.filePath);
    const { Name } = params.uc;
    const scenarios = params.scenarios || [];

    // Find this use case's describe block by its title, or add it.
    const findDescribe = () =>
      sourceFile
        .getStatements()
        .find((s) => Node.isExpressionStatement(s) && describeTitle(s) === Name) as ExpressionStatement | undefined;

    if (!findDescribe()) {
        sourceFile.addStatements(`describe(${JSON.stringify(Name)}, () => {\n});\n`);
    }

    const describeCall = findDescribe()?.getExpressionIfKind(SyntaxKind.CallExpression);
    const arrowFunc = describeCall?.getArguments()[1];
    if (arrowFunc && (Node.isArrowFunction(arrowFunc) || Node.isFunctionExpression(arrowFunc))) {
        for (const scenario of scenarios) {
            const testName = JSON.stringify(scenario.ID);
            const testBody = `it(${testName}, () => {
    const when = ${JSON.stringify(scenario.When || {})};
    const then = ${JSON.stringify(scenario.Then || {})};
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
  }
};

function tsMorphScopeToScope(s: string) {
    switch (s) {
        case "private": return 2; // ts.SyntaxKind.PrivateKeyword
        case "protected": return 3;
        case "public": return 1;
        default: return undefined;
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
      console.log(JSON.stringify({ jsonrpc: "2.0", id, error: { code: -32601, message: "Method not found" } }));
    }
  } catch (err: any) {
    console.log(JSON.stringify({ jsonrpc: "2.0", id, error: { code: -32603, message: err.message, stack: err.stack } }));
  }
});
