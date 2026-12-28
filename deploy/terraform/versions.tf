terraform {
  required_version = ">= 1.11"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.9"
    }
  }
}

locals {
  region = "us-east-1" # ADR 0013 has its prices. aws.sh names it too.
}

provider "aws" {
  region = local.region
  default_tags {
    tags = { Project = "seatgate" } # `make aws-check` looks for this tag
  }
}
