// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// ExecuteShape describes a use case's generated execute method. Inputs are the instance
// properties of the use case's <Name>Input class, in order.
type ExecuteShape struct {
	Found     bool     `json:"found"`
	HasInput  bool     `json:"hasInput"`
	HasOutput bool     `json:"hasOutput"`
	Inputs    []string `json:"inputs"`
}

// DescribeExecute reads the execute method of the class named className in the file at path, and
// the properties of the <className>Input class beside it. Found is false when the file, the class
// or the method is missing.
func DescribeExecute(filepath string, className string) (ExecuteShape, error) {
	var shape ExecuteShape
	err := callSidecar("DescribeExecute", map[string]interface{}{
		"filePath":  filepath,
		"className": className,
	}, &shape)
	return shape, err
}

// AdapterShape describes an adapter's module: whether it declares the adapter's class, the
// modules it imports at run time, and whether the class has a static environment property naming
// the environment variables it reads.
type AdapterShape struct {
	Found       bool     `json:"found"`
	Imports     []string `json:"imports"`
	Environment bool     `json:"environment"`
}

// DescribeAdapter reads the class named className in the file at path. Found is false when the
// file or the class is missing.
func DescribeAdapter(filepath string, className string) (AdapterShape, error) {
	var shape AdapterShape
	err := callSidecar("DescribeAdapter", map[string]interface{}{
		"filePath":  filepath,
		"className": className,
	}, &shape)
	return shape, err
}

// renderEntry renders the entry of a composition root, the exported functions that run a use case:
// for cli, main and the `if (import.meta.main)` guard that runs it when the file is the program
// Node started; for the Lambda entries, handler; for browser, mount and what it is made of (see
// renderBrowser). It returns the source and the names the entry imports from the use case's module.
func renderEntry(root ir.CompositionRoot) (string, []string) {
	entry := root.Entry
	imports := []string{ir.ErrorName(entry.UseCase)}
	if entry.HasInput {
		imports = append([]string{entry.UseCase + "Input"}, imports...)
	}
	if entry.Kind == ir.EntryLambdaHTTP {
		return renderLambdaHTTP(root.Name, entry), imports
	}
	if entry.Kind == ir.EntryLambdaS3Event {
		return renderLambdaS3Event(root.Name, entry), imports
	}
	if entry.Kind == ir.EntryBrowser {
		return renderBrowser(root), imports
	}
	return renderCLI(root.Name, entry), imports
}

// renderLambdaS3Event renders a lambda_s3_event entry: handler runs the use case once for each
// record of an Amazon S3 event notification, with an input made of the record's bucket, key (URL
// decoded, '+' meaning a space), size, etag and event time. A <UseCase>Error is logged and the
// record skipped, since running it again would fail the same way. Any other failure is logged,
// and handler throws after the last record if there was one, so Lambda retries the event.
func renderLambdaS3Event(rootName string, entry *ir.Entry) string {
	uc := entry.UseCase
	errName := ir.ErrorName(uc)

	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * handler runs %s for each record of an Amazon S3 event notification", uc)
	if entry.HasInput {
		b.WriteString(", with an input\n * made of the record's bucket, key (URL decoded), size, etag and event_time")
	}
	fmt.Fprintf(&b, ". A %s is logged\n"+
		" * and the record skipped. Any other failure is logged, and handler throws after the last record\n"+
		" * if there was one, so Lambda retries the event.\n */\n", errName)
	b.WriteString(`export async function handler(event: {
    Records?: {
        eventTime?: string;
        s3: { bucket: { name: string }; object: { key: string; size?: number; eTag?: string } };
    }[];
}): Promise<void> {
`)
	fmt.Fprintf(&b, "    const app = create%s();\n    const records = event.Records ?? [];\n    let failed = 0;\n", rootName)
	b.WriteString(`    for (const record of records) {
        const key = decodeURIComponent(record.s3.object.key.replace(/\+/g, " "));
`)
	if entry.HasInput {
		b.WriteString(`        const init = {
            bucket: record.s3.bucket.name,
            key,
            size: record.s3.object.size ?? 0,
            etag: record.s3.object.eTag ?? "",
            eventTime: record.eventTime ?? "",
        };
`)
	}
	fmt.Fprintf(&b, `        try {
            await %s;
        } catch (err) {
            if (err instanceof %s) {
                console.error(JSON.stringify({ key, kind: err.kind, message: err.message }));
                continue;
            }
            console.error(JSON.stringify({ key, kind: "internal", message: (err as Error).message }));
            failed++;
        }
    }
    if (failed > 0) {
        throw new Error(failed + " of " + records.length + " records failed");
    }
}
`, inputCall(entry), errName)
	return b.String()
}

// camelKeysTS is a nested function turning the snake_case keys of JSON input into property names.
const camelKeysTS = `    // camelKeys turns the snake_case keys of the JSON input into the input's property names.
    // Keys that are not lower snake_case, such as "Content-Type", are kept as they are.
    function camelKeys(value: unknown): unknown {
        if (Array.isArray(value)) {
            return value.map(camelKeys);
        }
        if (value === null || typeof value !== "object") {
            return value;
        }
        return Object.fromEntries(
            Object.entries(value).map(([k, v]) => [
                /^[a-z][a-z0-9_]*$/.test(k) ? k.replace(/_([a-z0-9])/g, (_, c: string) => c.toUpperCase()) : k,
                camelKeys(v),
            ]),
        );
    }

`

// snakeKeysTS is a nested function turning property names into snake_case JSON keys.
const snakeKeysTS = `    // snakeKeys turns the output's property names into snake_case JSON keys. Keys that are
    // not lower camelCase, such as "X-Amz-Signature", are kept as they are.
    function snakeKeys(value: unknown): unknown {
        if (Array.isArray(value)) {
            return value.map(snakeKeys);
        }
        if (value === null || typeof value !== "object" || value instanceof Date) {
            return value;
        }
        return Object.fromEntries(
            Object.entries(value).map(([k, v]) => [
                /^[a-z][a-zA-Z0-9]*$/.test(k) ? k.replace(/[A-Z]/g, (c) => "_" + c.toLowerCase()) : k,
                snakeKeys(v),
            ]),
        );
    }

`

// inputCall returns the call of the use case's execute method, constructing its input from init
// when it has one.
func inputCall(entry *ir.Entry) string {
	call := "app." + lowerFirst(entry.UseCase) + ".execute("
	if entry.HasInput {
		inputName := entry.UseCase + "Input"
		call += fmt.Sprintf("new %s(init as ConstructorParameters<typeof %s>[0])", inputName, inputName)
	}
	return call + ")"
}

// renderCLI renders a cli entry. main reads the input as JSON from its first argument or from
// stdin, with snake_case keys, runs the use case and prints its output as JSON with snake_case
// keys. It returns the exit code: 0 on success, otherwise 1, after printing the failure's kind and
// message to stderr as JSON. A failure that is not a <UseCase>Error is of kind internal.
func renderCLI(rootName string, entry *ir.Entry) string {
	uc := entry.UseCase
	errName := ir.ErrorName(uc)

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

`)
		b.WriteString(camelKeysTS)
	}
	if entry.HasOutput {
		b.WriteString(snakeKeysTS)
	}
	fmt.Fprintf(&b, "    const app = create%s();\n    try {\n", rootName)
	call := inputCall(entry)
	if entry.HasInput {
		fmt.Fprintf(&b, `        const text = args[0] ?? (process.stdin.isTTY ? "" : await readStdin());
        let init: unknown;
        try {
            init = camelKeys(JSON.parse(text.trim() === "" ? "{}" : text));
        } catch (err) {
            throw new %s(%q, "the input is not JSON: " + (err as Error).message);
        }
`, errName, ir.FailInvalidInput)
	}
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

// renderLambdaHTTP renders a lambda_http entry: handler serves a Lambda function URL request. It
// reads the input as JSON, with snake_case keys, from the request body (base64 decoded when the
// event says so), or from the query string when there is no body. It responds 200 with the output
// as JSON, with snake_case keys, or 204 with no body when the use case has no output. A
// <UseCase>Error responds with the status of its kind (see ir.HTTPStatus) and its kind and message
// as JSON. Any other failure is logged and responds 500 with kind internal, hiding its message.
// With entry.Auth, a request whose Authorization header isn't a bearer token that the adapter
// named entry.Auth verifies responds 401 with kind unauthorized, before the use case runs.
func renderLambdaHTTP(rootName string, entry *ir.Entry) string {
	uc := entry.UseCase
	errName := ir.ErrorName(uc)

	statuses := make([]string, 0, len(ir.FailureKinds))
	for _, kind := range ir.FailureKinds {
		statuses = append(statuses, fmt.Sprintf("%s: %d", kind, ir.HTTPStatus(kind)))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * handler runs %s for a Lambda function URL request. ", uc)
	if entry.Auth != "" {
		fmt.Fprintf(&b, "It responds 401 unless the\n * Authorization header is a bearer token that %s verifies. ", entry.Auth)
	}
	if entry.HasInput {
		b.WriteString("It reads the input as JSON, with\n * snake_case keys, from the request body, or from the query string when there is no body. ")
	}
	if entry.HasOutput {
		b.WriteString("It\n * responds 200 with the output as JSON, with snake_case keys.\n")
	} else {
		b.WriteString("It\n * responds 204 with no body.\n")
	}
	fmt.Fprintf(&b, " * A %s responds with the status of its kind and its kind and message as JSON. Any other\n"+
		" * failure is logged and responds 500 with kind internal.\n */\n", errName)
	param := "_event"
	if entry.HasInput || entry.Auth != "" {
		param = "event"
	}
	headers := ""
	if entry.Auth != "" {
		headers = "\n    headers?: Record<string, string | undefined>;"
	}
	fmt.Fprintf(&b, `export async function handler(%s: {
    body?: string;
    isBase64Encoded?: boolean;
    queryStringParameters?: Record<string, string | undefined>;%s
}): Promise<{ statusCode: number; headers: Record<string, string>; body: string }> {
    const statuses: Record<string, number> = { %s };

    // respond builds a response with value as its JSON body.
    function respond(statusCode: number, value: unknown) {
        return { statusCode, headers: { "content-type": "application/json" }, body: JSON.stringify(value) };
    }

`, param, headers, strings.Join(statuses, ", "))
	if entry.HasInput {
		b.WriteString(camelKeysTS)
	}
	if entry.HasOutput {
		b.WriteString(snakeKeysTS)
	}
	fmt.Fprintf(&b, "    const app = create%s();\n    try {\n", rootName)
	if entry.Auth != "" {
		fmt.Fprintf(&b, `        const authorization = event.headers?.["authorization"] ?? event.headers?.["Authorization"] ?? "";
        const token = /^Bearer\s+(\S+)$/i.exec(authorization)?.[1];
        if (token === undefined || (await new %s().verify(token)) === undefined) {
            return respond(%d, { kind: %q, message: "the request needs a valid bearer token" });
        }
`, entry.Auth, ir.HTTPStatus(ir.FailUnauthorized), ir.FailUnauthorized)
	}
	if entry.HasInput {
		fmt.Fprintf(&b, `        let init: unknown;
        if (event.body === undefined || event.body === "") {
            init = camelKeys({ ...event.queryStringParameters });
        } else {
            const text = event.isBase64Encoded ? Buffer.from(event.body, "base64").toString("utf8") : event.body;
            try {
                init = camelKeys(JSON.parse(text));
            } catch (err) {
                throw new %s(%q, "the request body is not JSON: " + (err as Error).message);
            }
        }
`, errName, ir.FailInvalidInput)
	}
	if entry.HasOutput {
		fmt.Fprintf(&b, "        const output = await %s;\n", inputCall(entry))
		b.WriteString("        return respond(200, snakeKeys(output));\n")
	} else {
		fmt.Fprintf(&b, "        await %s;\n", inputCall(entry))
		b.WriteString("        return { statusCode: 204, headers: {}, body: \"\" };\n")
	}
	fmt.Fprintf(&b, `    } catch (err) {
        if (err instanceof %s) {
            return respond(statuses[err.kind] ?? 500, { kind: err.kind, message: err.message });
        }
        console.error(err);
        return respond(500, { kind: "internal", message: "internal error" });
    }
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
