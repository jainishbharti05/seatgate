# The same limits as QueueLong and BookingErrors in ../prometheus/alerts.yml. The
# alarms show in the console and send nobody a message, like the local ones.

resource "aws_cloudwatch_metric_alarm" "queue_long" {
  alarm_name          = "seatgate-queue-long"
  alarm_description   = "More than 5,000 people wait. Raise the admission rate if holds are still fast."
  namespace           = "SeatGate"
  metric_name         = "seatgate_queue_length"
  statistic           = "Maximum"
  period              = 60
  evaluation_periods  = 2
  comparison_operator = "GreaterThanThreshold"
  threshold           = 5000
  treat_missing_data  = "notBreaching" # there is no sale
}

resource "aws_cloudwatch_metric_alarm" "booking_errors" {
  alarm_name          = "seatgate-booking-errors"
  alarm_description   = "More than 1% of the booking requests fail. A 409 for a taken seat or a 429 doesn't count."
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 1
  treat_missing_data  = "notBreaching" # nobody is booking

  metric_query {
    id          = "percent"
    expression  = "100 * FILL(errors, 0) / total"
    label       = "Failed booking requests in percent"
    return_data = true
  }
  metric_query {
    id = "errors"
    metric {
      namespace   = "SeatGate"
      metric_name = "seatgate_booking_requests_total"
      dimensions  = { result = "error" }
      stat        = "Sum"
      period      = 60
    }
  }
  metric_query {
    id = "total"
    metric {
      namespace   = "SeatGate"
      metric_name = "seatgate_booking_requests_total"
      stat        = "Sum"
      period      = 60
    }
  }
}

# For the whole account. AWS updates it a few times a day, so it catches things
# that were forgotten, not an expensive hour.
resource "aws_budgets_budget" "main" {
  name         = "seatgate"
  budget_type  = "COST"
  limit_amount = "5"
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  notification {
    notification_type          = "ACTUAL"
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    subscriber_email_addresses = [var.budget_email]
  }
}
