// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// browserInputExprs maps the property name of each input a browser entry can give its use case
// (ir.BrowserInputs, in camelCase) to the expression run builds it from.
var browserInputExprs = map[string]string{
	"token":       `current.token ?? ""`,
	"fileName":    "next.file.name",
	"contentType": "next.file.type",
	"size":        "next.file.size",
	"fileUrl":     "fileUrl",
}

// browserEnvAdapters returns the adapters a browser entry constructs that read the environment,
// sorted: those of entry.Environment among the use case's bound adapters and the sign-in adapter.
func browserEnvAdapters(root ir.CompositionRoot) []string {
	entry := root.Entry
	used := map[string]bool{}
	for _, uc := range root.UseCases {
		if uc.Name == entry.UseCase {
			for _, adapter := range uc.Bindings {
				used[adapter] = true
			}
		}
	}
	if entry.SignIn != "" {
		used[entry.SignIn] = true
	}
	var adapters []string
	for _, adapter := range entry.Environment {
		if used[adapter] && !slices.Contains(adapters, adapter) {
			adapters = append(adapters, adapter)
		}
	}
	slices.Sort(adapters)
	return adapters
}

// browserConstruct returns how mount constructs adapter: with the environment when it reads it.
func browserConstruct(entry *ir.Entry, adapter string) string {
	if slices.Contains(entry.Environment, adapter) {
		return "new " + adapter + "(env)"
	}
	return "new " + adapter + "()"
}

// browserUseCase returns how mount constructs the use case, with its bound adapters ordered by
// dependency name, like create<Name>.
func browserUseCase(root ir.CompositionRoot) string {
	entry := root.Entry
	var args []string
	for _, uc := range root.UseCases {
		if uc.Name != entry.UseCase {
			continue
		}
		deps := make([]string, 0, len(uc.Bindings))
		for dep := range uc.Bindings {
			deps = append(deps, dep)
		}
		slices.Sort(deps)
		for _, dep := range deps {
			args = append(args, browserConstruct(entry, uc.Bindings[dep]))
		}
	}
	return "new " + entry.UseCase + "(" + strings.Join(args, ", ") + ")"
}

// environmentNames renders the expression listing the environment variables the adapters read.
func environmentNames(adapters []string) string {
	spreads := make([]string, 0, len(adapters))
	for _, adapter := range adapters {
		spreads = append(spreads, "..."+adapter+".environment")
	}
	return "[" + strings.Join(spreads, ", ") + "]"
}

// renderBrowser renders a browser entry, which runs the use case in a web page:
//   - attributes(env) returns the attributes of the element the page mounts in, carrying the
//     environment the adapters read, so a page built in Node passes it to the browser;
//   - PageState, PageEvent and reduce are the page's state machine, and run runs the use case for
//     each queued file, one at a time, so both are tested without a DOM;
//   - mount renders the page in that element: a sign-in form with entry.SignIn, a drop zone with a
//     file picker, and the list of files with their status.
func renderBrowser(root ir.CompositionRoot) string {
	entry := root.Entry
	name := root.Name
	uc := entry.UseCase
	errName := ir.ErrorName(uc)
	envAdapters := browserEnvAdapters(root)
	names := environmentNames(envAdapters)
	signIn := entry.SignIn != ""
	fileURL := entry.HasInput && slices.Contains(entry.Inputs, "fileUrl")

	var b strings.Builder
	fmt.Fprintf(&b, `/**
 * attributes returns the attributes of the element %[1]s mounts in: data-arch-root, and
 * data-env-<variable> (lowercase) with the value in env of each environment variable its adapters
 * read. It doesn't touch the DOM, so it runs where the page is built, such as in Node.
 */
export function attributes(env: Readonly<Record<string, string | undefined>>): Record<string, string> {
    const attrs: Record<string, string> = { "data-arch-root": %[2]s };
    const names: readonly string[] = %[3]s;
    for (const name of names) {
        const value = env[name];
        if (value !== undefined) {
            attrs["data-env-" + name.toLowerCase()] = value;
        }
    }
    return attrs;
}

`, name, tsString(name), names)

	initial := "signed_in"
	if signIn {
		initial = "signed_out"
	}
	fmt.Fprintf(&b, `/**
 * PageState is what %[1]s shows: whether the user is signed in, with the token kept only in
 * memory, and each file added to the page, with its status, and the key %[2]s returned or the
 * kind and message of its failure.
 */
export interface PageState {
    readonly token: string | undefined;
    readonly signIn: { readonly status: "signed_out" | "signing_in" | "signed_in"; readonly message: string };
    readonly files: readonly {
        readonly id: number;
        readonly file: File;
        readonly status: "queued" | "uploading" | "done" | "failed";
        readonly key: string;
        readonly message: string;
    }[];
}

/** PageEvent is what can happen on %[1]s; reduce applies it to a PageState. */
export type PageEvent =
    | { readonly type: "sign_in_started" }
    | { readonly type: "signed_in"; readonly token: string }
    | { readonly type: "sign_in_failed"; readonly message: string }
    | { readonly type: "signed_out"; readonly id: number; readonly message: string }
    | { readonly type: "files_added"; readonly files: readonly File[] }
    | { readonly type: "upload_started"; readonly id: number }
    | { readonly type: "upload_done"; readonly id: number; readonly key: string }
    | { readonly type: "upload_failed"; readonly id: number; readonly message: string };

/**
 * reduce returns the state after event, leaving state as it is. undefined is the state before
 * anything happened: %[3]s, with no files. signed_out queues the file again and forgets the
 * token.
 */
export function reduce(state: PageState | undefined, event: PageEvent): PageState {
    const current: PageState = state ?? { token: undefined, signIn: { status: %[4]s, message: "" }, files: [] };
    // withFile changes the file whose id is id.
    function withFile(id: number, change: Partial<PageState["files"][number]>): PageState {
        return { ...current, files: current.files.map((f) => (f.id === id ? { ...f, ...change } : f)) };
    }
    switch (event.type) {
        case "sign_in_started":
            return { ...current, signIn: { status: "signing_in", message: "" } };
        case "signed_in":
            return { ...current, token: event.token, signIn: { status: "signed_in", message: "" } };
        case "sign_in_failed":
            return { ...current, token: undefined, signIn: { status: "signed_out", message: event.message } };
        case "signed_out":
            return { ...withFile(event.id, { status: "queued" }), token: undefined, signIn: { status: "signed_out", message: event.message } };
        case "files_added":
            return {
                ...current,
                files: [
                    ...current.files,
                    ...event.files.map((file, i) => ({ id: current.files.length + i, file, status: "queued" as const, key: "", message: "" })),
                ],
            };
        case "upload_started":
            return withFile(event.id, { status: "uploading" });
        case "upload_done":
            return withFile(event.id, { status: "done", key: event.key });
        case "upload_failed":
            return withFile(event.id, { status: "failed", message: event.message });
    }
}

`, name, uc, strings.ReplaceAll(initial, "_", " "), tsString(initial))

	// run
	doc := fmt.Sprintf("run runs %s for each queued file, one at a time, while the user is signed in, and "+
		"returns the state once no file is queued or the user is signed out.", uc)
	if entry.HasInput && len(entry.Inputs) > 0 {
		var held []string
		for _, input := range entry.Inputs {
			snake, _ := ir.BrowserInputName(input)
			held = append(held, ir.BrowserInputs[snake])
		}
		doc += " The input is made of " + proseList(held) + "."
	}
	doc += " dispatch applies an event to the page's state and returns the new state."
	if entry.HasOutput {
		doc += " A file is done with the key of the output, when it has one."
	}
	if signIn {
		doc += fmt.Sprintf(" A failure of kind %s signs the user out and queues the file again; any other failure fails "+
			"the file with its kind (internal unless it is a %s) and message.", ir.FailUnauthorized, errName)
	} else {
		doc += fmt.Sprintf(" A failure fails the file with its kind (internal unless it is a %s) and message.", errName)
	}
	b.WriteString(docComment(doc))
	fmt.Fprintf(&b, `export async function run(state: PageState, dispatch: (event: PageEvent) => PageState, useCase: Pick<%s, "execute">): Promise<PageState> {
    let current = state;
    for (;;) {
        const next = current.signIn.status === "signed_in" ? current.files.find((f) => f.status === "queued") : undefined;
        if (next === undefined) {
            return current;
        }
        current = dispatch({ type: "upload_started", id: next.id });
`, uc)
	indent := "        "
	if fileURL {
		b.WriteString("        const fileUrl = URL.createObjectURL(next.file);\n")
	}
	call := "useCase.execute()"
	if entry.HasInput {
		var fields []string
		for _, input := range entry.Inputs {
			fields = append(fields, fmt.Sprintf("                %s: %s,\n", input, browserInputExprs[input]))
		}
		call = fmt.Sprintf("useCase.execute(new %sInput({\n%s%s}))", uc, strings.Join(fields, ""), indent+"    ")
	}
	b.WriteString(indent + "try {\n")
	if entry.HasOutput {
		fmt.Fprintf(&b, "%s    const output: unknown = await %s;\n", indent, call)
		fmt.Fprintf(&b, "%s    const key = (output as { key?: unknown } | undefined)?.key;\n", indent)
		fmt.Fprintf(&b, "%s    current = dispatch({ type: \"upload_done\", id: next.id, key: typeof key === \"string\" ? key : \"\" });\n", indent)
	} else {
		fmt.Fprintf(&b, "%s    await %s;\n", indent, call)
		fmt.Fprintf(&b, "%s    current = dispatch({ type: \"upload_done\", id: next.id, key: \"\" });\n", indent)
	}
	fmt.Fprintf(&b, `        } catch (err) {
            const kind = err instanceof %s ? err.kind : "internal";
            const message = (err as Error).message;
`, errName)
	if signIn {
		fmt.Fprintf(&b, `            if (kind === %s) {
                current = dispatch({ type: "signed_out", id: next.id, message });
            } else {
                current = dispatch({ type: "upload_failed", id: next.id, message: kind + ": " + message });
            }
`, tsString(ir.FailUnauthorized))
	} else {
		b.WriteString("            current = dispatch({ type: \"upload_failed\", id: next.id, message: kind + \": \" + message });\n")
	}
	if fileURL {
		b.WriteString("        } finally {\n            URL.revokeObjectURL(fileUrl);\n")
	}
	b.WriteString("        }\n    }\n}\n\n")

	// mount
	fmt.Fprintf(&b, "/**\n * mount runs %s in root, an element with the attributes attributes returned. It builds the\n"+
		" * adapters with the environment read back from root, and renders ", name)
	if signIn {
		b.WriteString("a sign-in form, ")
	}
	b.WriteString("a drop zone with a file picker,\n * and a list of the files added, each with data-status, data-file and, once uploaded, data-key.")
	if signIn {
		b.WriteString("\n * The token is kept only in memory.")
	}
	b.WriteString("\n */\n")
	fmt.Fprintf(&b, `export function mount(root: HTMLElement | null = document.querySelector<HTMLElement>(%[1]s)): void {
    if (root === null) {
        throw new Error(%[2]s);
    }
    const env: Record<string, string | undefined> = {};
    const names: readonly string[] = %[3]s;
    for (const name of names) {
        const value = root.getAttribute("data-env-" + name.toLowerCase());
        if (value !== null) {
            env[name] = value;
        }
    }
`, tsString(`[data-arch-root="`+name+`"]`), tsString(name+`: no element has data-arch-root="`+name+`"`), names)
	if signIn {
		fmt.Fprintf(&b, "    const signIn = %s;\n", browserConstruct(entry, entry.SignIn))
	}
	fmt.Fprintf(&b, "    const useCase = %s;\n", browserUseCase(root))
	b.WriteString(`    const doc = root.ownerDocument;
    let state = reduce(undefined, { type: "files_added", files: [] });
    let running = false;

    // el creates an element with attributes and children.
    function el<K extends keyof HTMLElementTagNameMap>(tag: K, attrs: Record<string, string>, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
        const element = doc.createElement(tag);
        for (const [name, value] of Object.entries(attrs)) {
            element.setAttribute(name, value);
        }
        element.append(...children);
        return element;
    }

`)
	if signIn {
		b.WriteString(`    const username = el("input", { name: "username", autocomplete: "username", required: "" });
    const password = el("input", { name: "password", type: "password", autocomplete: "current-password", required: "" });
    const submit = el("button", { type: "submit" }, "Sign in");
    const alert = el("p", { role: "alert" });
    const form = el("form", {}, el("label", {}, "Username ", username), el("label", {}, "Password ", password), submit, alert);
`)
	}
	b.WriteString(`    const picker = el("input", { type: "file", multiple: "" });
    const zone = el("label", { "data-drop-zone": "" }, "Drop files here, or choose them ", picker);
    const list = el("ul", { "aria-live": "polite" });
`)
	if signIn {
		b.WriteString("    root.replaceChildren(form, zone, list);\n")
	} else {
		b.WriteString("    root.replaceChildren(zone, list);\n")
	}
	b.WriteString(`
    // render shows state.
    function render(): void {
`)
	if signIn {
		b.WriteString(`        form.hidden = state.signIn.status === "signed_in";
        submit.disabled = state.signIn.status === "signing_in";
        alert.textContent = state.signIn.message;
`)
	}
	b.WriteString(`        zone.hidden = state.signIn.status !== "signed_in";
        list.replaceChildren(...state.files.map((f) => {
            const text = f.file.name + ": " + (f.status === "failed" ? f.message : f.status);
            const item = el("li", { "data-status": f.status, "data-file": f.file.name }, text);
            if (f.key !== "") {
                item.setAttribute("data-key", f.key);
            }
            return item;
        }));
    }

    // dispatch applies event, shows the new state and returns it.
    function dispatch(event: PageEvent): PageState {
        state = reduce(state, event);
        render();
        return state;
    }

    // start runs the queued files, unless they are running.
    async function start(): Promise<void> {
        if (running) {
            return;
        }
        running = true;
        try {
            await run(state, dispatch, useCase);
        } finally {
            running = false;
        }
    }

    // add queues files and starts running them.
    function add(files: FileList | null | undefined): void {
        if (files === null || files === undefined || files.length === 0) {
            return;
        }
        dispatch({ type: "files_added", files: Array.from(files) });
        void start();
    }

`)
	if signIn {
		b.WriteString(`    form.addEventListener("submit", (event) => {
        event.preventDefault();
        dispatch({ type: "sign_in_started" });
        signIn.signIn(username.value, password.value).then(
            (token) => {
                password.value = "";
                if (token === undefined) {
                    dispatch({ type: "sign_in_failed", message: "Wrong username or password" });
                    return;
                }
                dispatch({ type: "signed_in", token });
                void start();
            },
            (err: unknown) => {
                dispatch({ type: "sign_in_failed", message: (err as Error).message });
            },
        );
    });
`)
	}
	b.WriteString(`    picker.addEventListener("change", () => {
        add(picker.files);
        picker.value = "";
    });
    zone.addEventListener("dragover", (event) => {
        event.preventDefault();
    });
    zone.addEventListener("drop", (event) => {
        event.preventDefault();
        add(event.dataTransfer?.files);
    });
    render();
}
`)
	return b.String()
}

// docComment renders text as a JSDoc comment, its lines wrapped at 100 columns.
func docComment(text string) string {
	var b strings.Builder
	b.WriteString("/**\n")
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && len(" * "+line+" "+word) > 100 {
			b.WriteString(" * " + line + "\n")
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		b.WriteString(" * " + line + "\n")
	}
	b.WriteString(" */\n")
	return b.String()
}

// proseList renders items as prose: a, b and c.
func proseList(items []string) string {
	if len(items) <= 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// GenerateCompositionRootTest adds the describe block named after a composition root with a
// browser entry, which tests its reduce and run functions with a fake use case, so it runs in
// Node with no DOM. It imports them from ./<Name>.ts, and the use case's error class. The block is
// added without checking for an existing one, so callers remove the symbol first.
func GenerateCompositionRootTest(filepath string, root ir.CompositionRoot) error {
	if root.Entry == nil || root.Entry.Kind != ir.EntryBrowser {
		return fmt.Errorf("composition root %s has no browser entry to test", root.Name)
	}
	uc := root.Entry.UseCase
	imports := []valueImport{
		{Name: "reduce", ModuleSpecifier: "./" + root.Name + ".ts"},
		{Name: "run", ModuleSpecifier: "./" + root.Name + ".ts"},
		{Name: ir.ErrorName(uc), ModuleSpecifier: "../application/" + uc + ".ts"},
	}
	return appendWithImports(filepath, renderBrowserSpec(root), imports, nil)
}

// renderBrowserSpec renders the describe block of a browser entry's spec. Its types come from
// reduce and run, so it needs no type-only imports.
func renderBrowserSpec(root ir.CompositionRoot) string {
	entry := root.Entry
	uc := entry.UseCase
	errName := ir.ErrorName(uc)
	record := entry.HasInput && len(entry.Inputs) > 0

	var b strings.Builder
	fmt.Fprintf(&b, `describe(%s, () => {
    type UseCase = Parameters<typeof run>[2];
    type Output = Awaited<ReturnType<UseCase["execute"]>>;

    // page returns the state of a page signed in with the token t, with a JPEG queued for each
    // name, and a dispatch that applies events to it.
    function page(...names: string[]) {
        let state = reduce(reduce(undefined, { type: "signed_in", token: "t" }), {
            type: "files_added",
            files: names.map((name) => new File(["photo " + name], name, { type: "image/jpeg" })),
        });
        const dispatch = (event: Parameters<typeof reduce>[1]): ReturnType<typeof reduce> => {
            state = reduce(state, event);
            return state;
        };
        return { state, dispatch };
    }

    // fake is a %s whose execute answers each call with the next answer: a key, or an error to
    // throw. It counts the calls, and how many ran at once at most.
    function fake(...answers: (string | Error)[]) {
`, tsString(root.Name), uc)
	param := ""
	if record {
		b.WriteString("        const inputs: Parameters<UseCase[\"execute\"]>[0][] = [];\n")
		param = "input"
	} else if entry.HasInput {
		param = "_input"
	}
	b.WriteString("        const stats = { calls: 0, running: 0, maxRunning: 0 };\n        const useCase: UseCase = {\n")
	fmt.Fprintf(&b, "            async execute(%s) {\n", param)
	if record {
		b.WriteString("                inputs.push(input);\n")
	}
	b.WriteString(`                stats.calls++;
                stats.running++;
                stats.maxRunning = Math.max(stats.maxRunning, stats.running);
                await new Promise((resolve) => setTimeout(resolve, 5));
                stats.running--;
                const answer = answers.shift();
                if (answer === undefined) {
                    throw new Error("unexpected call " + stats.calls);
                }
                if (answer instanceof Error) {
                    throw answer;
                }
                return { key: answer } as unknown as Output;
            },
        };
`)
	if record {
		b.WriteString("        return { inputs, stats, useCase };\n    }\n\n")
	} else {
		b.WriteString("        return { stats, useCase };\n    }\n\n")
	}

	b.WriteString(`    it("reduce queues the files added and keeps the token", () => {
        const { state } = page("a.jpg", "b.jpg");
        if (state.token !== "t" || state.signIn.status !== "signed_in") {
            throw new Error("unexpected sign-in " + JSON.stringify(state.signIn));
        }
        const files = state.files.map((f) => f.id + ":" + f.file.name + ":" + f.status).join(",");
        if (files !== "0:a.jpg:queued,1:b.jpg:queued") {
            throw new Error("unexpected files " + files);
        }
    });

`)
	key := func(k string) string {
		if entry.HasOutput {
			return k
		}
		return ""
	}
	destructure := "stats, useCase"
	if record {
		destructure = "inputs, stats, useCase"
	}
	fmt.Fprintf(&b, `    it("run runs %s for the queued files one at a time", async () => {
        const { state, dispatch } = page("a.jpg", "b.jpg");
        const { %s } = fake("uploads/a.jpg", "uploads/b.jpg");
        const done = await run(state, dispatch, useCase);
        const files = done.files.map((f) => f.status + ":" + f.key).join(",");
        if (files !== %s) {
            throw new Error("unexpected files " + files);
        }
        if (stats.maxRunning !== 1 || stats.calls !== 2) {
            throw new Error("expected 2 calls, one at a time, got " + JSON.stringify(stats));
        }
`, uc, destructure, tsString("done:"+key("uploads/a.jpg")+",done:"+key("uploads/b.jpg")))
	if record {
		checks := []string{"input === undefined"}
		for _, input := range entry.Inputs {
			switch input {
			case "token":
				checks = append(checks, `input.token !== "t"`)
			case "fileName":
				checks = append(checks, `input.fileName !== "a.jpg"`)
			case "contentType":
				checks = append(checks, `input.contentType !== "image/jpeg"`)
			case "size":
				checks = append(checks, "input.size !== 11")
			}
		}
		fmt.Fprintf(&b, `        const input = inputs[0];
        if (%s) {
            throw new Error("unexpected input " + JSON.stringify(input));
        }
`, strings.Join(checks, " || "))
		if slices.Contains(entry.Inputs, "fileUrl") {
			b.WriteString(`        if (!input.fileUrl.startsWith("blob:")) {
            throw new Error("expected an object URL, got " + input.fileUrl);
        }
        const revoked = await fetch(input.fileUrl).then(() => false, () => true);
        if (!revoked) {
            throw new Error("expected the object URL to be revoked");
        }
`)
		}
	}
	b.WriteString("    });\n\n")

	fmt.Fprintf(&b, `    it("run fails a file with the kind and message of its failure and goes on", async () => {
        const { state, dispatch } = page("a.png", "b.jpg", "c.jpg");
        const { useCase } = fake(new %s(%s, "jpeg_only"), new Error("boom"), "uploads/c.jpg");
        const done = await run(state, dispatch, useCase);
        const files = done.files.map((f) => f.status + ":" + f.message + ":" + f.key).join(",");
        if (files !== %s) {
            throw new Error("unexpected files " + files);
        }
    });
`, errName, tsString(ir.FailInvalidInput), tsString("failed:"+ir.FailInvalidInput+": jpeg_only:,failed:internal: boom:,done::"+key("uploads/c.jpg")))

	if entry.SignIn != "" {
		fmt.Fprintf(&b, `
    it("run signs the user out on %[1]s and queues the file again", async () => {
        const { state, dispatch } = page("a.jpg", "b.jpg");
        const { stats, useCase } = fake(new %[2]s(%[3]s, "the token is not valid"));
        const done = await run(state, dispatch, useCase);
        if (done.token !== undefined || done.signIn.status !== "signed_out" || done.signIn.message !== "the token is not valid") {
            throw new Error("unexpected sign-in " + JSON.stringify(done.signIn));
        }
        const files = done.files.map((f) => f.status).join(",");
        if (files !== "queued,queued" || stats.calls !== 1) {
            throw new Error("unexpected files " + files + " after " + stats.calls + " calls");
        }
    });
`, ir.FailUnauthorized, errName, tsString(ir.FailUnauthorized))
	} else {
		fmt.Fprintf(&b, `
    it("run fails a file on %[1]s, since there is no sign-in", async () => {
        const { state, dispatch } = page("a.jpg");
        const { useCase } = fake(new %[2]s(%[3]s, "the token is not valid"));
        const done = await run(state, dispatch, useCase);
        const files = done.files.map((f) => f.status + ":" + f.message).join(",");
        if (files !== %[4]s || done.signIn.status !== "signed_in") {
            throw new Error("unexpected files " + files);
        }
    });
`, ir.FailUnauthorized, errName, tsString(ir.FailUnauthorized), tsString("failed:"+ir.FailUnauthorized+": the token is not valid"))
	}
	b.WriteString("});\n")
	return b.String()
}
