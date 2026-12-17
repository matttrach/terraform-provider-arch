// Copyright matttrach 2026

package arch_composition_root

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	"github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	_ resource.Resource                   = &compositionRootResource{}
	_ resource.ResourceWithConfigure      = &compositionRootResource{}
	_ resource.ResourceWithModifyPlan     = &compositionRootResource{}
	_ resource.ResourceWithValidateConfig = &compositionRootResource{}
	_ resource.ResourceWithImportState    = &compositionRootResource{}
	_ resource.ResourceWithUpgradeState   = &compositionRootResource{}
)

func NewCompositionRootResource() resource.Resource {
	return &compositionRootResource{}
}

type compositionRootResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type useCaseWiringModel struct {
	Name     types.String `tfsdk:"name"`
	Bindings types.Map    `tfsdk:"bindings"`
}

type entryModel struct {
	Kind    types.String `tfsdk:"kind"`
	UseCase types.String `tfsdk:"use_case"`
	Auth    types.String `tfsdk:"auth"`
	SignIn  types.String `tfsdk:"sign_in"`
}

type compositionRootResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	UseCases     types.List   `tfsdk:"use_cases"`
	Entry        types.Object `tfsdk:"entry"`
	Bundle       types.Object `tfsdk:"bundle"`
	Dependencies types.Map    `tfsdk:"dependencies"`
	Fragments    types.List   `tfsdk:"fragments"`
	Drift        types.List   `tfsdk:"drift"`
}

func (r *compositionRootResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_composition_root"
}

func (r *compositionRootResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates the composition root that wires concrete adapters into use cases. " +
			"In Go it is `cmd/<name>/main.go`: a `<Name>` struct holding the wired use cases, a `New<Name>` " +
			"constructor that calls each use case's `New<UseCase>` constructor with its adapters, and `main`. " +
			"In TypeScript it is `app/<Name>.ts`: a `<Name>` interface and a `create<Name>` factory. " +
			"A missing or mistyped binding fails verification, because the generated code does not compile. " +
			"With an `entry` (TypeScript only), the file also runs one use case as a program, or in a web page.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the composition root, an exported identifier such as `RefundsAPI`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"use_cases": schema.ListNestedAttribute{
				MarkdownDescription: "The use cases to wire, in the order they appear in the generated code.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Validators:          []schemavalidator.String{names.ExportedIdentifier()},
							MarkdownDescription: "The name of the use case, usually `arch_use_case.<x>.name`.",
							Required:            true,
						},
						"bindings": schema.MapAttribute{
							MarkdownDescription: "The adapter injected into each of the use case's dependencies, " +
								"keyed by dependency name, usually `arch_adapter.<x>.name`.",
							ElementType: types.StringType,
							Optional:    true,
						},
					},
				},
			},
			"entry": schema.SingleNestedAttribute{
				MarkdownDescription: "Runs one of the wired use cases (TypeScript only). A `cli` entry adds an exported `main` " +
					"to `app/<Name>.ts` and an `if (import.meta.main)` guard that calls it, so " +
					"`node --experimental-transform-types app/<Name>.ts` runs it. A `lambda_http` entry adds an exported " +
					"`handler` for an AWS Lambda function URL, and a `lambda_s3_event` entry one for Amazon S3 event " +
					"notifications. A `browser` entry adds a web page that runs the use case for each file the user " +
					"drops on it: `attributes`, `mount`, `reduce`, `run`, `PageState` and `PageEvent`, tested by " +
					"`app/<Name>.spec.ts`. `bundle` says how to build any of them. The use case needs a " +
					"generated `execute`: give it `steps` or a `result`.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						MarkdownDescription: "How the use case is run. `cli` reads the input as JSON, with snake_case keys, " +
							"from the first argument or from stdin, and prints the output as JSON, with snake_case keys. It exits " +
							"with 0 on success; otherwise it prints `{\"kind\": …, \"message\": …}` to stderr and exits with 1. A " +
							"failure that is not the use case's error is of kind `internal`. `lambda_http` reads the input as JSON, " +
							"with snake_case keys, from the request body (base64 decoded when the event says so) or, without a " +
							"body, from the query string. It responds 200 with the output as JSON, with snake_case keys, or 204 " +
							"when the use case has no output. A failure of the use case's error responds with its kind and message " +
							"as JSON and the status of its kind: `invalid_input` 400, `unauthorized` 401, `forbidden` 403, " +
							"`not_found` 404 and `conflict` 409. Any other error is logged and responds 500 with kind `internal`, " +
							"hiding its message. `lambda_s3_event` runs the use case once for each record of the event, with an " +
							"input made of the record's `bucket`, `key` (URL decoded), `size`, `etag` and `event_time`, so the use " +
							"case's inputs must be among those (all strings, except `size`, an `int`). A failure of the use case's " +
							"error is logged and the record skipped; after the last record, the handler throws if any other error " +
							"happened, so Lambda retries the event. `browser` renders, in the element with " +
							"`data-arch-root=\"<Name>\"` (and the attributes `attributes(env)` returns, which carry the environment " +
							"variables its adapters read from the page's build to the browser), a sign-in form when the entry " +
							"has `sign_in`, a drop zone with a file picker, and a list of the files with their status. It runs the " +
							"use case for each file, one at a time, with an input made of `token` (the token the user signed in " +
							"with), `file_name`, `content_type`, `size` and `file_url` (an object URL of the file, revoked once " +
							"the use case is done), so the use case's inputs must be among those (all strings, except `size`, an " +
							"`int`), with `token` exactly when the entry has `sign_in`. A failure of kind `unauthorized` signs " +
							"the user out and queues the file again; any other failure fails the file with its kind and " +
							"message. The adapters it constructs must run in browsers: of a kind that does, such as " +
							"`http_json`, or hand-written with no `node:` imports. Those that declare the environment " +
							"variables they read (`static environment`) get them from the page; the others are constructed " +
							"with no arguments.",
						Required: true,
					},
					"use_case": schema.StringAttribute{
						Validators:          []schemavalidator.String{names.ExportedIdentifier()},
						MarkdownDescription: "The use case to run, one of `use_cases`.",
						Required:            true,
					},
					"auth": schema.StringAttribute{
						Validators: []schemavalidator.String{names.ExportedIdentifier()},
						MarkdownDescription: "The adapter that authenticates requests (`lambda_http` only), such as one of the " +
							"`aws_cognito_auth` kind: its port declares `Verify(token string)` returning an optional " +
							"`map(string)`. A request whose `Authorization` header isn't `Bearer <token>`, with a token the adapter " +
							"verifies, responds 401 with kind `unauthorized` before the use case runs. The handler imports the " +
							"adapter from `adapters/<auth>.ts` and constructs it with no arguments.",
						Optional: true,
					},
					"sign_in": schema.StringAttribute{
						Validators: []schemavalidator.String{names.ExportedIdentifier()},
						MarkdownDescription: "The adapter the user signs in with (`browser` only): its port declares " +
							"`SignIn(username string, password string)` returning an optional `string`, the token, or null when " +
							"the password is wrong. The page shows a sign-in form, keeps the token only in memory and gives it to " +
							"the use case as its `token` input. The page imports the adapter from `adapters/<sign_in>.ts` and " +
							"constructs it with the environment when it declares the variables it reads, and with no arguments " +
							"otherwise.",
						Optional: true,
					},
				},
			},
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
			"dependencies": schema.MapAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The npm packages the bundle loads at run time instead of inlining them, by name, with " +
					"exact versions, usually `merge(arch_adapter.<x>.dependencies, ...)` over the bound adapters. With a " +
					"`lambda_http` or `lambda_s3_event` entry, `bundle.command` installs them into `dist/<Name>/node_modules` " +
					"for Lambda on Linux arm64 (`architectures = [\"arm64\"]`), so zip the whole `dist/<Name>` directory. " +
					"Ignored for a `cli` entry, whose bundle runs where it is built, and for a `browser` entry, whose bundle " +
					"includes everything.",
				Optional: true,
			},
			"bundle": schema.SingleNestedAttribute{
				MarkdownDescription: "How to bundle the entry into a single file with esbuild (a development dependency of the " +
					"scaffolded project); null without an entry. Run `command` in the target after `npm install`. For a " +
					"`lambda_http` or `lambda_s3_event` entry, zip `out_file` (or its directory, `dist/<Name>`, with " +
					"`dependencies`) and set the function's handler to `handler` (runtime `nodejs24.x`). A `cli` bundle " +
					"runs with `node <out_file>` on Node.js 24 or later, with no other files, such as in a build " +
					"pipeline. A `browser` bundle is an ES module for browsers: a page loads it and calls `mount()`, " +
					"after rendering the element with the attributes `attributes(env)` returns. Paths are relative to the " +
					"target and use forward slashes.",
				Computed: true,
				Attributes: map[string]schema.Attribute{
					"entry_point": schema.StringAttribute{
						MarkdownDescription: "The file to bundle, `app/<Name>.ts`.",
						Computed:            true,
					},
					"out_file": schema.StringAttribute{
						MarkdownDescription: "The bundle esbuild writes, an ES module: `dist/<Name>/<Name>.mjs` for a `browser` " +
							"entry, and `dist/<Name>/index.mjs` for the others.",
						Computed: true,
					},
					"handler": schema.StringAttribute{
						MarkdownDescription: "The Lambda handler setting for the bundle, `index.handler`; null for a `cli` or `browser` entry.",
						Computed:            true,
					},
					"command": schema.StringAttribute{
						MarkdownDescription: "The command that writes `out_file`, and installs `dependencies` beside it, run in the target.",
						Computed:            true,
					},
				},
			},
		},
	}
}

func (r *compositionRootResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*provider_data.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", provider_data.UnexpectedConfigureTypeDetail(req.ProviderData))
		return
	}
	r.targetPath = pd.TargetPath
	r.language = pd.Language
}

func (r *compositionRootResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.generate(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read re-locates the composition root in the target (no staging). If any of its
// symbols is gone, the resource is removed from state so Terraform recreates it.
func (r *compositionRootResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.refs(data.Name.ValueString(), entryKind(data))
	fragments, drift, found, diags := fragment.Refresh(ctx, r.codeClient, r.targetPath, refs, data.Fragments)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	data.ID = types.StringValue(refs[0].ID())
	data.Fragments = fragments
	data.Drift = drift
	data.Bundle = bundle(data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update regenerates the composition root, for example after a use case or binding changes.
func (r *compositionRootResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.generate(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete removes the composition root's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *compositionRootResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		resp.Diagnostics.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	if err := fragment.Remove(r.codeClient, staging, r.refs(data.Name.ValueString(), entryKind(data))); err != nil {
		resp.Diagnostics.AddError("Code Removal Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		resp.Diagnostics.AddError("TDD Verification Failed", err.Error())
		return
	}

	if err := r.workspaceClient.Commit(staging, r.targetPath); err != nil {
		resp.Diagnostics.AddError("Staging Commit Error", err.Error())
		return
	}
}

// defaultClients lazily falls back to the OS clients; unit tests inject memory clients instead.
func (r *compositionRootResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate validates the composition root, upserts it into a staging copy of the target,
// verifies the staging copy, records the fragments, and commits it back.
func (r *compositionRootResource) generate(ctx context.Context, data *compositionRootResourceModel, diags *diag.Diagnostics) {
	rootIR := compositionRootIR(ctx, *data, diags)
	if diags.HasError() {
		return
	}
	if err := validator.ValidateCompositionRoot(&rootIR); err != nil {
		diags.AddError("SOLID Validation Error", err.Error())
		return
	}
	if rootIR.Entry != nil && r.language != "typescript" {
		diags.AddAttributeError(path.Root("entry"), "Unsupported Language",
			fmt.Sprintf("entry is only supported for TypeScript targets, and the provider's language is %q. Set language = \"typescript\" in the provider block, or remove entry.", r.language))
		return
	}

	if r.targetPath == "" {
		diags.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	rootFile := filepath.Join(staging, r.rootPath(rootIR.Name))
	if err := r.codeClient.WriteCompositionRoot(rootFile, r.language, rootIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(rootIR.Name, entryKind(*data))
	fragments, found, d := fragment.Locate(ctx, r.codeClient, staging, refs)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !found {
		diags.AddError("Code Generation Error", fmt.Sprintf("generated fragment %s not found", refs[0].ID()))
		return
	}

	if err := r.workspaceClient.Commit(staging, r.targetPath); err != nil {
		diags.AddError("Staging Commit Error", err.Error())
		return
	}

	data.ID = types.StringValue(refs[0].ID())
	data.Fragments = fragments
	data.Drift = fragment.NoDrift()
	data.Bundle = bundle(*data)
}

// compositionRootIR converts the model, keeping the configured use case order.
func compositionRootIR(ctx context.Context, data compositionRootResourceModel, diags *diag.Diagnostics) ir.CompositionRoot {
	root := ir.CompositionRoot{Name: data.Name.ValueString()}
	if hasEntry(data) {
		var entry entryModel
		diags.Append(data.Entry.As(ctx, &entry, basetypes.ObjectAsOptions{})...)
		root.Entry = &ir.Entry{Kind: entry.Kind.ValueString(), UseCase: entry.UseCase.ValueString(), Auth: entry.Auth.ValueString(),
			SignIn: entry.SignIn.ValueString()}
	}
	if data.UseCases.IsNull() || data.UseCases.IsUnknown() {
		return root
	}
	var useCases []useCaseWiringModel
	diags.Append(data.UseCases.ElementsAs(ctx, &useCases, false)...)
	for _, uc := range useCases {
		wiring := ir.UseCaseWiring{Name: uc.Name.ValueString()}
		if !uc.Bindings.IsNull() && !uc.Bindings.IsUnknown() {
			diags.Append(uc.Bindings.ElementsAs(ctx, &wiring.Bindings, false)...)
		}
		root.UseCases = append(root.UseCases, wiring)
	}
	return root
}

// hasEntry reports whether the composition root runs a use case.
func hasEntry(data compositionRootResourceModel) bool {
	return !data.Entry.IsNull() && !data.Entry.IsUnknown()
}

// entryKind is the kind of the composition root's entry, or "" when it has none.
func entryKind(data compositionRootResourceModel) string {
	if !hasEntry(data) {
		return ""
	}
	kind, ok := data.Entry.Attributes()["kind"].(types.String)
	if !ok {
		return ""
	}
	return kind.ValueString()
}

// refs are the fragments the composition root owns; the first is the primary one named by `id`. A
// browser entry also owns its spec.
func (r *compositionRootResource) refs(name string, entryKind string) []fragment.Ref {
	path := r.rootPath(name)
	var refs []fragment.Ref
	for _, symbol := range code_client.CompositionRootSymbols(r.language, name, entryKind) {
		refs = append(refs, fragment.Ref{Path: path, Symbol: symbol})
	}
	if r.language == "typescript" && entryKind == ir.EntryBrowser {
		refs = append(refs, fragment.Ref{Path: code_client.CompositionRootTestPath(path), Symbol: name})
	}
	return refs
}

// rootPath is the composition root's file, relative to the target root: the main package
// cmd/<name>/main.go in Go, and app/<Name>.ts beside the other layers in TypeScript.
func (r *compositionRootResource) rootPath(name string) string {
	if r.language == "typescript" {
		return filepath.Join("app", name+".ts")
	}
	return filepath.Join("cmd", strings.ToLower(name), "main.go")
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform, and
// plans the bundle, which only depends on the configuration.
func (r *compositionRootResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}
	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("bundle"), bundle(data))...)
}

// bundleAttrTypes are the attribute types of bundle.
var bundleAttrTypes = map[string]attr.Type{
	"entry_point": types.StringType,
	"out_file":    types.StringType,
	"handler":     types.StringType,
	"command":     types.StringType,
}

// bundle says how to bundle the composition root's entry with esbuild. It is unknown until the
// name, the entry's kind and the dependencies are known, and null without an entry. A cli bundle
// runs with node wherever it is built, so it has no handler and installs no dependencies; nor does
// a browser bundle, which includes everything for browsers.
func bundle(data compositionRootResourceModel) types.Object {
	if data.Name.IsUnknown() || data.Entry.IsUnknown() {
		return types.ObjectUnknown(bundleAttrTypes)
	}
	if !hasEntry(data) {
		return types.ObjectNull(bundleAttrTypes)
	}
	if kind, ok := data.Entry.Attributes()["kind"].(types.String); ok && kind.IsUnknown() {
		return types.ObjectUnknown(bundleAttrTypes)
	}
	kind := entryKind(data)
	name := data.Name.ValueString()
	entryPoint := "app/" + name + ".ts"
	if kind == ir.EntryBrowser {
		outFile := "dist/" + name + "/" + name + ".mjs"
		return types.ObjectValueMust(bundleAttrTypes, map[string]attr.Value{
			"entry_point": types.StringValue(entryPoint),
			"out_file":    types.StringValue(outFile),
			"handler":     types.StringNull(),
			"command": types.StringValue("npx --no esbuild " + entryPoint +
				" --bundle --platform=browser --format=esm --target=es2022 --outfile=" + outFile),
		})
	}
	if kind != ir.EntryCLI && !ir.EntryIsLambda(kind) {
		return types.ObjectNull(bundleAttrTypes)
	}
	outFile := "dist/" + name + "/index.mjs"
	command := "npx --no esbuild " + entryPoint + " --bundle --platform=node --target=node24 --format=esm " +
		"--main-fields=module,main --outfile=" + outFile
	handler := types.StringNull()
	if ir.EntryIsLambda(kind) {
		packages, known := installPackages(data.Dependencies)
		if !known {
			return types.ObjectUnknown(bundleAttrTypes)
		}
		if len(packages) > 0 {
			// The packages are for Lambda (Linux, arm64, glibc), whatever machine bundles them, and the
			// directory gets no package.json, so the bundle stays an ES module by its .mjs extension.
			command += " && npm install --prefix dist/" + name + " --no-save --no-package-lock --omit=dev " +
				"--os=linux --cpu=arm64 --libc=glibc " + strings.Join(packages, " ")
		}
		handler = types.StringValue("index.handler")
	}
	return types.ObjectValueMust(bundleAttrTypes, map[string]attr.Value{
		"entry_point": types.StringValue(entryPoint),
		"out_file":    types.StringValue(outFile),
		"handler":     handler,
		"command":     types.StringValue(command),
	})
}

// dependenciesPath is the path of the dependencies attribute.
var dependenciesPath = path.Root("dependencies")

// ValidateConfig checks each known dependency is an npm package with an exact version, so the
// bundle command installs exactly what the adapters were written against.
func (r *compositionRootResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var deps types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, dependenciesPath, &deps)...)
	if resp.Diagnostics.HasError() || deps.IsNull() || deps.IsUnknown() {
		return
	}
	elements := deps.Elements()
	for _, name := range slices.Sorted(maps.Keys(elements)) {
		version, ok := elements[name].(types.String)
		if !ok || version.IsNull() || version.IsUnknown() {
			continue
		}
		if err := kinds.NpmDependency(name, version.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(dependenciesPath.AtMapKey(name), "Invalid Composition Root Dependencies", err.Error())
		}
	}
}

// installPackages are the dependencies as sorted `name@version` arguments to npm install, and
// whether they are known. Invalid ones, which ValidateConfig rejects, are left out.
func installPackages(deps types.Map) ([]string, bool) {
	if deps.IsUnknown() {
		return nil, false
	}
	elements := deps.Elements()
	var packages []string
	for _, name := range slices.Sorted(maps.Keys(elements)) {
		version, ok := elements[name].(types.String)
		if !ok || version.IsUnknown() {
			return nil, false
		}
		if version.IsNull() || kinds.NpmDependency(name, version.ValueString()) != nil {
			continue
		}
		packages = append(packages, name+"@"+version.ValueString())
	}
	return packages, true
}

// ImportState imports a composition root by its `id`, `cmd/<name>/main.go#<Name> (Go) or app/<Name>.ts#<Name> (TypeScript)`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *compositionRootResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "cmd/<name>/main.go#<Name> (Go) or app/<Name>.ts#<Name> (TypeScript)", func(parts []string, symbol string) (map[string]string, string, bool) {
		return map[string]string{"name": symbol}, r.refs(symbol, "")[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *compositionRootResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
