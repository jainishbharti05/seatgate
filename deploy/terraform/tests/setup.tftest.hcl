# `make test-terraform`. The mocks take the place of AWS: they make up what
# it would answer, so this needs no account and can't create anything.
mock_provider "aws" {
  mock_data "aws_availability_zones" {
    defaults = { names = ["us-east-1a", "us-east-1b"] }
  }
  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/mock" }
  }
  mock_resource "aws_lb" {
    defaults = { arn = "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/mock/1" }
  }
  mock_resource "aws_lb_target_group" {
    defaults = { arn = "arn:aws:elasticloadbalancing:us-east-1:123456789012:targetgroup/mock/1" }
  }
  mock_resource "aws_lb_listener" {
    defaults = { arn = "arn:aws:elasticloadbalancing:us-east-1:123456789012:listener/app/mock/1/1" }
  }
  mock_resource "aws_service_discovery_service" {
    defaults = { arn = "arn:aws:servicediscovery:us-east-1:123456789012:service/srv-mock" }
  }
}

mock_provider "random" {}

variables {
  allowed_cidr = "203.0.113.7/32"
  budget_email = "someone@example.com"
}

# Applying to a mock creates nothing. It fills in the values that a plan leaves open.
run "setup" {
  command = apply

  assert {
    condition     = [for r in aws_vpc_security_group_ingress_rule.tasks : r.cidr_ipv4 if r.cidr_ipv4 != null] == []
    error_message = "Only the load balancer may take requests from outside."
  }
  assert {
    condition     = aws_vpc_security_group_ingress_rule.visitors.cidr_ipv4 == "203.0.113.7/32"
    error_message = "The load balancer must be closed to everyone except allowed_cidr."
  }
  assert {
    condition     = !aws_db_instance.main.publicly_accessible
    error_message = "Postgres must not have a public address."
  }
  assert {
    condition = alltrue([for c in jsondecode(aws_ecs_task_definition.main["api"].container_definitions) :
    [for e in c.environment : e.value if e.name == "METRICS_ADDR"] == ["127.0.0.1:9464"] if c.name == "api"])
    error_message = "Only the collector in the same task may read the metrics."
  }
  assert {
    condition = alltrue(flatten([for task in aws_ecs_task_definition.main :
      [for c in jsondecode(task.container_definitions) :
        [for e in try(c.environment, []) : !contains(keys(aws_ssm_parameter.secret), e.name)]
    ]]))
    error_message = "Secrets must come from Parameter Store, because everyone who can see a task sees its environment."
  }
  assert {
    condition     = alltrue([for s in aws_ecs_service.main : s.deployment_maximum_percent == 100])
    error_message = "An update must not start extra tasks. Postgres has no connections for them."
  }
}

run "everyone_is_refused" {
  command = plan
  variables {
    allowed_cidr = "0.0.0.0/0"
  }
  expect_failures = [var.allowed_cidr]
}

run "a_whole_network_is_refused" {
  command = plan
  variables {
    allowed_cidr = "10.0.0.0/8"
  }
  expect_failures = [var.allowed_cidr]
}
