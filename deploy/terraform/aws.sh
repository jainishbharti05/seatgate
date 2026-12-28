#!/bin/sh
# `make aws-up`, `make aws-down` and `make aws-check`. Nobody has run them against
# AWS yet, see README.md. They need the AWS CLI, Terraform and Docker.
set -eu
cd "$(dirname "$0")"
region=us-east-1

case $1 in
up)
    : "${ALLOWED_CIDR:?is missing. Who may open SeatGate? For example ALLOWED_CIDR=203.0.113.7/32}"
    : "${BUDGET_EMAIL:?is missing. Who gets a message at 5 dollars?}"
    export TF_VAR_allowed_cidr="$ALLOWED_CIDR" TF_VAR_budget_email="$BUDGET_EMAIL"
    echo "This costs money until you run 'make aws-down': about 0.35 dollars an hour, over 200 a month."
    echo "It goes to this AWS account:"
    aws sts get-caller-identity --query Account --output text
    terraform init
    # First only the place for the images, because the services need them to start.
    terraform apply -target=aws_ecr_repository.main
    repository=$(terraform output -raw repository)
    aws ecr get-login-password --region "$region" | docker login --username AWS --password-stdin "${repository%%/*}"
    docker buildx build --platform linux/arm64 --push --tag "$repository:seatgate" ../../api
    docker buildx build --platform linux/arm64 --push --tag "$repository:fakepay" --target fakepay ../../api
    terraform apply
    ;;
down)
    # Terraform asks for the variables here too, but doesn't use them.
    export TF_VAR_allowed_cidr=192.0.2.1/32 TF_VAR_budget_email=nobody@example.com
    terraform destroy
    ;;
check)
    found=$(aws resourcegroupstaggingapi get-resources --region "$region" --tag-filters Key=Project,Values=seatgate \
        --query 'ResourceTagMappingList[].ResourceARN' --output text)
    # Old task definitions stay listed for good, and cost nothing.
    left=$(echo "$found" | tr '\t' '\n' | grep -v -e ':task-definition/' -e '^None$' -e '^$' || true)
    if [ -n "$left" ]; then
        echo "Still there. AWS can list things for a while after they are gone, so check again in some minutes:"
        echo "$left"
        exit 1
    fi
    echo "Nothing with the tag Project=seatgate is left in $region."
    ;;
esac
