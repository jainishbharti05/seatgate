# Everything is in public subnets, because private ones need a NAT gateway to
# download images, and that costs more than the api does. The security groups
# below keep visitors out: only the load balancer takes requests from outside.

data "aws_availability_zones" "available" {
  state = "available"
}

resource "aws_vpc" "main" {
  cidr_block           = "10.0.0.0/16"
  enable_dns_hostnames = true # for the names in services.tf
  tags                 = { Name = "seatgate" }
}

resource "aws_internet_gateway" "main" {
  vpc_id = aws_vpc.main.id
}

# A load balancer and a database need two zones.
resource "aws_subnet" "public" {
  count             = 2
  vpc_id            = aws_vpc.main.id
  cidr_block        = cidrsubnet(aws_vpc.main.cidr_block, 8, count.index)
  availability_zone = data.aws_availability_zones.available.names[count.index]
  tags              = { Name = "seatgate-${count.index}" }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.main.id
  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.main.id
  }
}

resource "aws_route_table_association" "public" {
  count          = 2
  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public.id
}

resource "aws_security_group" "load_balancer" {
  name   = "seatgate-load-balancer"
  vpc_id = aws_vpc.main.id
}

resource "aws_security_group" "tasks" {
  name   = "seatgate-tasks"
  vpc_id = aws_vpc.main.id
}

resource "aws_security_group" "databases" {
  name   = "seatgate-databases"
  vpc_id = aws_vpc.main.id
}

# The only rule that lets anyone in from outside.
resource "aws_vpc_security_group_ingress_rule" "visitors" {
  security_group_id = aws_security_group.load_balancer.id
  cidr_ipv4         = var.allowed_cidr
  ip_protocol       = "tcp"
  from_port         = 80
  to_port           = 80
}

resource "aws_vpc_security_group_egress_rule" "load_balancer" {
  security_group_id            = aws_security_group.load_balancer.id
  referenced_security_group_id = aws_security_group.tasks.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8090
}

# 8080 is the api and 8090 is fakepay. The tasks also call each other: the api
# and the worker call fakepay, and fakepay sends webhooks to the api.
resource "aws_vpc_security_group_ingress_rule" "tasks" {
  for_each = {
    load_balancer = aws_security_group.load_balancer.id
    tasks         = aws_security_group.tasks.id
  }
  security_group_id            = aws_security_group.tasks.id
  referenced_security_group_id = each.value
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8090
}

# Tasks download their images and send logs over the internet.
resource "aws_vpc_security_group_egress_rule" "tasks" {
  security_group_id = aws_security_group.tasks.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

resource "aws_vpc_security_group_ingress_rule" "databases" {
  for_each                     = { postgres = 5432, redis = 6379 }
  security_group_id            = aws_security_group.databases.id
  referenced_security_group_id = aws_security_group.tasks.id
  ip_protocol                  = "tcp"
  from_port                    = each.value
  to_port                      = each.value
}
