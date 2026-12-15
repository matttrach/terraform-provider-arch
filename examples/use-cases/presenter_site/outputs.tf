output "presenter_id" {
  value = arch_presenter.site.id
}

output "fragments" {
  description = "The files and symbols the presenter owns."
  value       = [for f in arch_presenter.site.fragments : "${f.path}#${f.symbol}"]
}
