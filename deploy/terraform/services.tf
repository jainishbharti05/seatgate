# `make aws-up` builds both images and pushes them before anything else exists.
resource "aws_ecr_repository" "main" {
  name         = "seatgate"
  force_delete = true # with the images in it
}

resource "aws_ecs_cluster" "main" {
  name = "seatgate"
}

resource "aws_cloudwatch_log_group" "main" {
  for_each          = toset(["services", "metrics"])
  name              = "/seatgate/${each.key}"
  retention_in_days = 7
}

# Names inside the network, such as fakepay.seatgate.internal.
resource "aws_service_discovery_private_dns_namespace" "main" {
  name = "seatgate.internal"
  vpc  = aws_vpc.main.id
}

resource "aws_service_discovery_service" "main" {
  for_each      = toset(["api", "fakepay"])
  name          = each.key
  force_destroy = true

  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.main.id
    dns_records {
      type = "A"
      ttl  = 5
    }
  }
}

locals {
  image = {
    seatgate = "${aws_ecr_repository.main.repository_url}:seatgate"
    fakepay  = "${aws_ecr_repository.main.repository_url}:fakepay"
  }

  fakepay_url = "http://fakepay.${aws_service_discovery_private_dns_namespace.main.name}:8090"

  # What deploy/compose.yaml gives to the api and the worker.
  environment = {
    REDIS_URL         = "rediss://${aws_elasticache_replication_group.main.primary_endpoint_address}:6379/0"
    STRIPE_API_BASE   = local.fakepay_url
    STRIPE_SECRET_KEY = "sk_test_fakepay" # fakepay takes any
  }

  # Runs before the api and the worker, in the same task. When several start at
  # once, one updates the database and the others wait for it.
  migrate = {
    name             = "migrate"
    image            = local.image.seatgate
    command          = ["migrate"]
    essential        = false # it ends, and the task goes on
    secrets          = [local.secret_from.DATABASE_URL]
    logConfiguration = local.logs.migrate
  }

  tasks = {
    api = {
      cpu    = 1024
      memory = 2048
      count  = 2
      port   = 8080
      containers = [local.migrate, {
        name         = "api"
        image        = local.image.seatgate
        command      = ["api"]
        dependsOn    = [{ containerName = "migrate", condition = "SUCCESS" }]
        portMappings = [{ containerPort = 8080 }]
        # 10 seconds to go on working, 10 to finish requests and 5 for telemetry.
        stopTimeout = 30
        environment = [for name, value in merge(local.environment, {
          SHUTDOWN_DELAY = "10s"
          ADMIN_USERNAME = "admin"
          # Without a certificate there is no HTTPS, which secure cookies need.
          INSECURE_COOKIES = "true"
          # Only for the collector next to it, which shares this address. The
          # numbers must not be public.
          METRICS_ADDR = "127.0.0.1:9464"
        }) : { name = name, value = value }]
        secrets          = values(local.secret_from)
        logConfiguration = local.logs.api
        }, {
        # Reads the metrics and sends those that alarms.tf needs to CloudWatch.
        name             = "collector"
        image            = "public.ecr.aws/aws-observability/aws-otel-collector:v0.52.0"
        essential        = false # people can buy seats without it
        environment      = [{ name = "AOT_CONFIG_CONTENT", value = file("${path.module}/collector.yaml") }]
        logConfiguration = local.logs.collector
      }]
    }
    worker = {
      cpu    = 256
      memory = 512
      count  = 1
      port   = null
      containers = [local.migrate, {
        name      = "worker"
        image     = local.image.seatgate
        command   = ["worker"]
        dependsOn = [{ containerName = "migrate", condition = "SUCCESS" }]
        environment = [for name, value in merge(local.environment, {
          PUBLIC_URL = "http://${aws_lb.main.dns_name}" # for links in emails
        }) : { name = name, value = value }]
        secrets          = [local.secret_from.DATABASE_URL, local.secret_from.TICKET_KEY]
        logConfiguration = local.logs.worker
      }]
    }
    # Keeps payments in memory, so there can be only one.
    fakepay = {
      cpu    = 256
      memory = 512
      count  = 1
      port   = 8090
      containers = [{
        name         = "fakepay"
        image        = local.image.fakepay
        portMappings = [{ containerPort = 8090 }]
        environment = [for name, value in {
          WEBHOOK_URL    = "http://api.${aws_service_discovery_private_dns_namespace.main.name}:8080/webhooks/stripe"
          MIN_DELAY      = "200ms"
          MAX_DELAY      = "800ms"
          DUPLICATE_RATE = "0.1"
          DROP_RATE      = "0.02"
        } : { name = name, value = value }]
        secrets          = [local.secret_from.STRIPE_WEBHOOK_SECRET]
        logConfiguration = local.logs.fakepay
      }]
    }
  }

  secret_from = { for name, parameter in aws_ssm_parameter.secret : name => { name = name, valueFrom = parameter.arn } }

  logs = { for name in ["migrate", "api", "worker", "fakepay", "collector"] : name => {
    logDriver = "awslogs"
    options = {
      awslogs-group         = aws_cloudwatch_log_group.main["services"].name
      awslogs-region        = local.region
      awslogs-stream-prefix = name
    }
  } }
}

resource "aws_ecs_task_definition" "main" {
  for_each                 = local.tasks
  family                   = "seatgate-${each.key}"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = each.value.cpu
  memory                   = each.value.memory
  execution_role_arn       = aws_iam_role.main["start"].arn
  task_role_arn            = aws_iam_role.main["run"].arn
  container_definitions    = jsonencode(each.value.containers)

  runtime_platform {
    cpu_architecture        = "ARM64"
    operating_system_family = "LINUX"
  }
}

resource "aws_ecs_service" "main" {
  for_each        = local.tasks
  name            = each.key
  cluster         = aws_ecs_cluster.main.id
  task_definition = aws_ecs_task_definition.main[each.key].arn
  desired_count   = each.value.count
  launch_type     = "FARGATE"
  # An update stops old tasks before it starts new ones. Postgres has no
  # connections left for a third api.
  deployment_minimum_healthy_percent = each.value.count > 1 ? 50 : 0
  deployment_maximum_percent         = 100
  # The first start waits for the migrations.
  health_check_grace_period_seconds = each.value.port == null ? null : 120

  network_configuration {
    subnets          = aws_subnet.public[*].id
    security_groups  = [aws_security_group.tasks.id]
    assign_public_ip = true # the way out, since there is no NAT gateway
  }

  dynamic "load_balancer" {
    for_each = each.value.port == null ? [] : [each.value.port]
    content {
      target_group_arn = aws_lb_target_group.main[each.key].arn
      container_name   = each.key
      container_port   = load_balancer.value
    }
  }

  dynamic "service_registries" {
    for_each = each.value.port == null ? [] : [each.key]
    content {
      registry_arn = aws_service_discovery_service.main[service_registries.value].arn
    }
  }

  # What tasks need but don't mention.
  depends_on = [
    aws_lb_listener.http,
    aws_lb_listener_rule.fakepay,
    aws_route_table_association.public,
    aws_iam_role_policy.start,
    aws_iam_role_policy.run,
  ]
}

# "start" is for ECS while it starts a task, and "run" for what runs in it.
resource "aws_iam_role" "main" {
  for_each = toset(["start", "run"])
  name     = "seatgate-${each.key}"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ecs-tasks.amazonaws.com" }
    }]
  })
}

resource "aws_iam_role_policy" "start" {
  name = "start"
  role = aws_iam_role.main["start"].id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
      {
        Effect   = "Allow"
        Action   = ["ecr:BatchCheckLayerAvailability", "ecr:GetDownloadUrlForLayer", "ecr:BatchGetImage"]
        Resource = aws_ecr_repository.main.arn
      },
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.main["services"].arn}:*"
      },
      { Effect = "Allow", Action = "ssm:GetParameters", Resource = [for p in aws_ssm_parameter.secret : p.arn] },
    ]
  })
}

# Only the collector calls AWS.
resource "aws_iam_role_policy" "run" {
  name = "run"
  role = aws_iam_role.main["run"].id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
      Resource = "${aws_cloudwatch_log_group.main["metrics"].arn}:*"
    }]
  })
}
