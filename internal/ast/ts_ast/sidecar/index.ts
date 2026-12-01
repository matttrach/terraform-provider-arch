import { Project, SyntaxKind } from "ts-morph";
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

const handlers: Record<string, (params: any) => Promise<any> | any> = {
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
    const { scenarios } = params;

    // Find or add a describe block
    let foundDescribe = false;
    for (const stmt of sourceFile.getStatements()) {
        if (stmt.getKindName() === "ExpressionStatement") {
            const expr = (stmt as any).getExpression();
            if (expr.getKindName() === "CallExpression" && expr.getExpression().getText() === "describe") {
                foundDescribe = true;
            }
        }
    }

    if (!foundDescribe) {
        sourceFile.addStatements(`describe("${Name}", () => {\n});\n`);
    }

    // Now we want to insert test cases. We'll just re-write the describe block for simplicity or inject text.
    // To properly use ts-morph for tests, we can find the describe CallExpression and add statements to its arrow function.
    const describeCall = sourceFile.getDescendantsOfKind(SyntaxKind.CallExpression).find(
        (c) => c.getExpression().getText() === "describe" && c.getArguments()[0]?.getText() === `"${Name}"`
    );

    if (describeCall) {
        const arrowFunc = describeCall.getArguments()[1];
        if (arrowFunc && (arrowFunc.getKindName() === "ArrowFunction" || arrowFunc.getKindName() === "FunctionExpression")) {
            for (const scenario of scenarios) {
                const testName = scenario.ID;
                const testBody = `it("${testName}", () => {
    const when = ${JSON.stringify(scenario.When || {})};
    const then = ${JSON.stringify(scenario.Then || {})};
    // Assert logic goes here
    if (then.expect_success) {
        console.log("Asserting", then.expect_success);
    }
});`;
                // Very naive insertion for MVP
                const existingText = arrowFunc.getText();
                if (!existingText.includes(`"${testName}"`)) {
                    const block = (arrowFunc as any).getBody();
                    block.addStatements(testBody);
                }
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
  try {
    const req = JSON.parse(line);
    const handler = handlers[req.method];
    if (handler) {
      const result = await handler(req.params);
      console.log(JSON.stringify({ jsonrpc: "2.0", id: req.id, result }));
    } else {
      console.log(JSON.stringify({ jsonrpc: "2.0", id: req.id, error: { code: -32601, message: "Method not found" } }));
    }
  } catch (err: any) {
    console.log(JSON.stringify({ jsonrpc: "2.0", id: req.id, error: { code: -32603, message: err.message, stack: err.stack } }));
  }
});
