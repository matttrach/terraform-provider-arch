# Import a composition root by its id: cmd/<name>/main.go#<Name> (Go) or app/<Name>.ts#<Name> (TypeScript).
# Its use cases come from the configuration: the first apply after the import updates it
# in place, regenerating the same code.
terraform import arch_composition_root.refunds_api "cmd/refundsapi/main.go#RefundsAPI"
