# Import a use case by its id: application/<Name>.<go|ts>#<Name>.
# Its other attributes come from the configuration: the first apply after the import
# updates it in place, regenerating the same code.
terraform import arch_use_case.issue_refund "application/IssueRefund.go#IssueRefund"
