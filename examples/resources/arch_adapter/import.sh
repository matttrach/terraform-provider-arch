# Import an adapter by its id: adapters/<Name>.<go|ts>#<Name>.
# Its other attributes come from the configuration: the first apply after the import
# updates it in place, regenerating the same code.
terraform import arch_adapter.payment_reader_sql "adapters/PaymentReaderSQL.go#PaymentReaderSQL"
