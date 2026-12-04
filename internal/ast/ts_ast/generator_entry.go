// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// ExecuteShape describes a use case's generated execute method.
type ExecuteShape struct {
	Found     bool `json:"found"`
	HasInput  bool `json:"hasInput"`
	HasOutput bool `json:"hasOutput"`
}

// DescribeExecute reads the execute method of the class named className in the file at path.
// Found is false when the file, the class or the method is missing.
func DescribeExecute(filepath string, className string) (ExecuteShape, error) {
	var shape ExecuteShape
	err := callSidecar("DescribeExecute", map[string]interface{}{
		"filePath":  filepath,
		"className": className,
	}, &shape)
	return shape, err
}

// renderEntry renders the entry of a composition root: an exported main function and the
// `if (import.meta.main)` guard that runs it when the file is the program Node started. It
// returns the source and the names main imports from the use case's module.
func renderEntry(root ir.CompositionRoot) (string, []string) {
	entry := root.Entry
	imports := []string{ir.ErrorName(entry.UseCase)}
	if entry.HasInput {
		imports = append([]string{entry.UseCase + "Input"}, imports...)
	}
	return renderCLI(root.Name, entry), imports
}

// renderCLI renders a cli entry. main reads the input as JSON from its first argument or from
// stdin, with snake_case keys, runs the use case and prints its output as JSON with snake_case
// keys. It returns the exit code: 0 on success, otherwise 1, after printing the failure's kind and
// message to stderr as JSON. A failure that is not a <UseCase>Error is of kind internal.
func renderCLI(rootName string, entry *ir.Entry) string {
	uc := entry.UseCase
	errName := ir.ErrorName(uc)
	inputName := uc + "Input"

	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * main runs %s from the command line. ", uc)
	if entry.HasInput {
		b.WriteString("It reads the input as JSON, with snake_case keys,\n * from the first argument or from stdin. ")
	}
	if entry.HasOutput {
		b.WriteString("It prints the output as JSON, with snake_case keys.\n * ")
	} else {
		b.WriteString("\n * ")
	}
	fmt.Fprintf(&b, "It returns the exit code: 0 on success, otherwise 1, after printing the kind and the message\n"+
		" * of the failure to stderr as JSON. A failure that is not a %s is of kind internal.\n */\n", errName)
	param := "_args"
	if entry.HasInput {
		param = "args"
	}
	fmt.Fprintf(&b, "export async function main(%s: string[]): Promise<number> {\n", param)
	if entry.HasInput {
		b.WriteString(`    async function readStdin(): Promise<string> {
        let text = "";
        for await (const chunk of process.stdin) {
            text += chunk;
        }
        return text;
    }

    // camelKeys turns the snake_case keys of the JSON input into the input's property names.
    function camelKeys(value: unknown): unknown {
        if (Array.isArray(value)) {
            return value.map(camelKeys);
        }
        if (value === null || typeof value !== "object") {
            return value;
        }
        return Object.fromEntries(
            Object.entries(value).map(([k, v]) => [k.replace(/_([a-z0-9])/g, (_, c: string) => c.toUpperCase()), camelKeys(v)]),
        );
    }

`)
	}
	if entry.HasOutput {
		b.WriteString(`    // snakeKeys turns the output's property names into snake_case JSON keys.
    function snakeKeys(value: unknown): unknown {
        if (Array.isArray(value)) {
            return value.map(snakeKeys);
        }
        if (value === null || typeof value !== "object" || value instanceof Date) {
            return value;
        }
        return Object.fromEntries(
            Object.entries(value).map(([k, v]) => [k.replace(/[A-Z]/g, (c) => "_" + c.toLowerCase()), snakeKeys(v)]),
        );
    }

`)
	}
	fmt.Fprintf(&b, "    const app = create%s();\n    try {\n", rootName)
	call := "app." + lowerFirst(uc) + ".execute("
	if entry.HasInput {
		fmt.Fprintf(&b, `        const text = args[0] ?? (process.stdin.isTTY ? "" : await readStdin());
        let init: unknown;
        try {
            init = camelKeys(JSON.parse(text.trim() === "" ? "{}" : text));
        } catch (err) {
            throw new %s(%q, "the input is not JSON: " + (err as Error).message);
        }
`, errName, ir.FailInvalidInput)
		call += fmt.Sprintf("new %s(init as ConstructorParameters<typeof %s>[0])", inputName, inputName)
	}
	call += ")"
	if entry.HasOutput {
		fmt.Fprintf(&b, "        const output = await %s;\n", call)
		b.WriteString("        process.stdout.write(JSON.stringify(snakeKeys(output)) + \"\\n\");\n")
	} else {
		fmt.Fprintf(&b, "        await %s;\n", call)
	}
	fmt.Fprintf(&b, `        return 0;
    } catch (err) {
        const kind = err instanceof %s ? err.kind : "internal";
        process.stderr.write(JSON.stringify({ kind, message: (err as Error).message }) + "\n");
        return 1;
    }
}

if (import.meta.main) {
    process.exitCode = await main(process.argv.slice(2));
}
`, errName)
	return b.String()
}

// lowerFirst turns a type name into the matching property name: IssueRefund -> issueRefund.
func lowerFirst(name string) string {
	if name == "" {
		return name
	}
	return strings.ToLower(name[:1]) + name[1:]
}
