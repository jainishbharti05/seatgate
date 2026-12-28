resource "aws_lb" "main" {
  name                       = "seatgate"
  load_balancer_type         = "application"
  subnets                    = aws_subnet.public[*].id
  security_groups            = [aws_security_group.load_balancer.id]
  drop_invalid_header_fields = true
}

# A task that stops answers 503 on /healthz. The load balancer notices after two
# checks, so within 10 seconds, and the task works on for SHUTDOWN_DELAY.
resource "aws_lb_target_group" "main" {
  for_each             = { api = 8080, fakepay = 8090 }
  name                 = "seatgate-${each.key}"
  vpc_id               = aws_vpc.main.id
  target_type          = "ip"
  protocol             = "HTTP"
  port                 = each.value
  deregistration_delay = 15

  health_check {
    path                = "/healthz"
    interval            = 5
    timeout             = 2
    healthy_threshold   = 2
    unhealthy_threshold = 2
  }
}

resource "aws_lb_listener" "http" {
  load_balancer_arn = aws_lb.main.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.main["api"].arn
  }
}

# Shoppers pay at Stripe directly, so they have to reach its stand-in too.
resource "aws_lb_listener_rule" "fakepay" {
  listener_arn = aws_lb_listener.http.arn
  priority     = 1

  condition {
    path_pattern {
      values = ["/v1/*"]
    }
  }
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.main["fakepay"].arn
  }
}
