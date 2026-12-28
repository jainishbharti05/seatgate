output "url" {
  description = "The API. The web page stays on your machine."
  value       = "http://${aws_lb.main.dns_name}"
}

output "repository" {
  value = aws_ecr_repository.main.repository_url
}

output "admin_password" {
  description = "For the name admin. Show it with: terraform output admin_password"
  value       = random_password.generated["admin"].result
  sensitive   = true
}
