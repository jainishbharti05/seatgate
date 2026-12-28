# The api speaks plain HTTP here, because a certificate needs a
# domain. So this must never be open to everyone.
variable "allowed_cidr" {
  description = "The addresses that may open SeatGate, for example yours: 203.0.113.7/32"
  type        = string

  validation {
    condition     = can(cidrnetmask(var.allowed_cidr)) && try(tonumber(split("/", var.allowed_cidr)[1]) >= 24, false)
    error_message = "Use an IPv4 range of at most 256 addresses, such as 203.0.113.7/32."
  }
}

variable "budget_email" {
  description = "Who gets a message when the AWS account has spent $5 in a month"
  type        = string

  validation {
    condition     = strcontains(var.budget_email, "@")
    error_message = "This must be an email address."
  }
}
