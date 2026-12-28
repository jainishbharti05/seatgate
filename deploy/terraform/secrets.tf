# Terraform makes up every secret, so nobody has to type or store one. They are
# also in the state file on your machine, which .gitignore keeps out of git.
# There is no Stripe key, because payments go to fakepay.
resource "random_password" "generated" {
  for_each = toset(["postgres", "session", "token", "ticket", "webhook", "admin"])
  length   = 40
  special  = false # the one for Postgres goes into a URL
}

locals {
  secrets = {
    DATABASE_URL = format("postgres://%s:%s@%s/%s?sslmode=require",
      aws_db_instance.main.username, random_password.generated["postgres"].result,
    aws_db_instance.main.endpoint, aws_db_instance.main.db_name)
    SESSION_KEY           = random_password.generated["session"].result
    TOKEN_KEY             = random_password.generated["token"].result
    TICKET_KEY            = random_password.generated["ticket"].result
    STRIPE_WEBHOOK_SECRET = random_password.generated["webhook"].result
    ADMIN_PASSWORD_HASH   = random_password.generated["admin"].bcrypt_hash
  }
}

# Parameter Store costs nothing for these. Secrets Manager would.
resource "aws_ssm_parameter" "secret" {
  for_each = toset(["DATABASE_URL", "SESSION_KEY", "TOKEN_KEY", "TICKET_KEY", "STRIPE_WEBHOOK_SECRET", "ADMIN_PASSWORD_HASH"])
  name     = "/seatgate/${each.key}"
  type     = "SecureString"
  value    = local.secrets[each.key]
}
