resource "aws_db_subnet_group" "main" {
  name       = "seatgate"
  subnet_ids = aws_subnet.public[*].id
}

resource "aws_db_parameter_group" "main" {
  name   = "seatgate"
  family = "postgres18"

  # RDS would derive this from the memory. The two api tasks and the worker use
  # at most 58, see docs/ARCHITECTURE.md.
  parameter {
    name         = "max_connections"
    value        = "100"
    apply_method = "pending-reboot" # it can't change while Postgres runs
  }
}

# No backups and no snapshot at the end, because it lives for a few hours and
# holds only made-up people.
resource "aws_db_instance" "main" {
  identifier              = "seatgate"
  engine                  = "postgres"
  engine_version          = "18"
  instance_class          = "db.t4g.micro"
  allocated_storage       = 20
  storage_type            = "gp3"
  storage_encrypted       = true
  db_name                 = "seatgate"
  username                = "seatgate"
  password                = random_password.generated["postgres"].result
  db_subnet_group_name    = aws_db_subnet_group.main.name
  parameter_group_name    = aws_db_parameter_group.main.name
  vpc_security_group_ids  = [aws_security_group.databases.id]
  publicly_accessible     = false
  backup_retention_period = 0
  skip_final_snapshot     = true
  apply_immediately       = true
}

resource "aws_elasticache_subnet_group" "main" {
  name       = "seatgate"
  subnet_ids = aws_subnet.public[*].id
}

resource "aws_elasticache_parameter_group" "main" {
  name   = "seatgate"
  family = "valkey8"

  # ElastiCache would throw away keys that have an expiry when memory runs out,
  # and all keys of the waiting room have one. Better to refuse new people than
  # to lose the line.
  parameter {
    name  = "maxmemory-policy"
    value = "noeviction"
  }
}

# Valkey is the open source fork of Redis. ElastiCache has no Redis newer than 7.
# One node without a replica: if it is lost, tickets restore the line.
resource "aws_elasticache_replication_group" "main" {
  replication_group_id       = "seatgate"
  description                = "Waiting room and rate limits"
  engine                     = "valkey"
  engine_version             = "8.1"
  node_type                  = "cache.t4g.micro"
  num_cache_clusters         = 1
  automatic_failover_enabled = false
  parameter_group_name       = aws_elasticache_parameter_group.main.name
  subnet_group_name          = aws_elasticache_subnet_group.main.name
  security_group_ids         = [aws_security_group.databases.id]
  transit_encryption_enabled = true
  at_rest_encryption_enabled = true
  apply_immediately          = true
}
