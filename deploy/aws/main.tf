# RAS on one small EC2 instance, reachable over HTTPS.
#
# Nothing secret passes through Terraform or its state. The Cloudflare token
# lives in Parameter Store, put there by hand, and the instance reads it at
# boot. The settings file holds only hashes of RAS tokens.
#
# There is no SSH. Shell access, when needed, is through Systems Manager.

terraform {
  required_version = ">= 1.6"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
}

provider "aws" {
  profile = var.profile
  region  = var.region
  default_tags { tags = { project = "ras-test" } }
}

variable "profile" {
  type    = string
  default = "jenu-sandbox"
}

variable "region" {
  type    = string
  default = "ap-south-1"
}

variable "cloudflare_token_parameter" {
  description = "Name of the SecureString parameter that holds the Cloudflare API token."
  type        = string
  default     = "/ras/cloudflare-api-token"
}

data "aws_caller_identity" "me" {}
data "aws_vpc" "default" { default = true }
data "aws_ssm_parameter" "ami" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
}

locals {
  # A public IP as a hostname, so the server can get a real certificate
  # without owning a domain: 13.200.1.2 becomes 13-200-1-2.sslip.io.
  host = "${replace(aws_eip.ras.public_ip, ".", "-")}.sslip.io"
}

# ---- what the instance downloads at boot ----

resource "aws_s3_bucket" "artifacts" {
  bucket        = "ras-test-${data.aws_caller_identity.me.account_id}"
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "artifacts" {
  bucket                  = aws_s3_bucket.artifacts.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_object" "binary" {
  bucket      = aws_s3_bucket.artifacts.id
  key         = "ras"
  source      = "${path.module}/build/ras"
  source_hash = filemd5("${path.module}/build/ras")
}

resource "aws_s3_object" "settings" {
  bucket      = aws_s3_bucket.artifacts.id
  key         = "ras.json"
  source      = "${path.module}/build/ras.json"
  source_hash = filemd5("${path.module}/build/ras.json")
}

# The ras binaries RAS offers at /cli/, for pipelines and hosts to fetch.
resource "aws_s3_object" "cli" {
  for_each    = fileset("${path.module}/build/cli", "*")
  bucket      = aws_s3_bucket.artifacts.id
  key         = "cli/${each.value}"
  source      = "${path.module}/build/cli/${each.value}"
  source_hash = filemd5("${path.module}/build/cli/${each.value}")
}

# The script that puts all of the above on the machine.
resource "aws_s3_object" "update" {
  bucket = aws_s3_bucket.artifacts.id
  key    = "ras-update"
  content = templatefile("${path.module}/update.sh.tftpl", {
    bucket    = aws_s3_bucket.artifacts.id
    region    = var.region
    parameter = var.cloudflare_token_parameter
    cli       = fileset("${path.module}/build/cli", "*")
  })
}

# ---- what the instance is allowed to do ----

resource "aws_iam_role" "ras" {
  name = "ras-test"
  assume_role_policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "ec2.amazonaws.com" } }]
  })
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.ras.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_role_policy" "read" {
  name = "read-its-own-files"
  role = aws_iam_role.ras.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = "s3:GetObject", Resource = "${aws_s3_bucket.artifacts.arn}/*" },
      {
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "arn:aws:ssm:${var.region}:${data.aws_caller_identity.me.account_id}:parameter${var.cloudflare_token_parameter}"
      },
    ]
  })
}

resource "aws_iam_instance_profile" "ras" {
  name = "ras-test"
  role = aws_iam_role.ras.name
}

# ---- the network: HTTPS in, and port 80 only so the certificate can be issued ----

resource "aws_security_group" "ras" {
  name        = "ras-test"
  description = "HTTPS to RAS"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    description = "HTTPS"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  ingress {
    description = "HTTP, for certificate issuance and the redirect to HTTPS"
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

# ---- the machine ----

resource "aws_eip" "ras" {
  domain = "vpc"
}

resource "aws_instance" "ras" {
  ami                    = data.aws_ssm_parameter.ami.value
  instance_type          = "t4g.small"
  iam_instance_profile   = aws_iam_instance_profile.ras.name
  vpc_security_group_ids = [aws_security_group.ras.id]

  metadata_options {
    http_tokens = "required"
  }
  root_block_device {
    volume_size = 10
    encrypted   = true
  }

  user_data = templatefile("${path.module}/boot.sh.tftpl", {
    bucket    = aws_s3_bucket.artifacts.id
    region    = var.region
    parameter = var.cloudflare_token_parameter
    host      = local.host
  })

  tags       = { Name = "ras-test" }
  depends_on = [aws_s3_object.binary, aws_s3_object.settings, aws_s3_object.update, aws_iam_role_policy.read]

  # What changes on a running machine arrives through ras-update, so neither a
  # newer image nor a changed boot script replaces it and its ledger.
  lifecycle {
    ignore_changes = [ami, user_data]
  }
}

resource "aws_eip_association" "ras" {
  instance_id   = aws_instance.ras.id
  allocation_id = aws_eip.ras.id
}

output "url" {
  value = "https://${local.host}"
}

output "instance_id" {
  value = aws_instance.ras.id
}

output "update_command" {
  description = "Run after uploading a new binary or settings file with `terraform apply`."
  value       = "aws ssm send-command --profile ${var.profile} --region ${var.region} --instance-ids ${aws_instance.ras.id} --document-name AWS-RunShellScript --parameters commands='aws s3 cp s3://${aws_s3_bucket.artifacts.id}/ras-update /usr/local/bin/ras-update --region ${var.region} && chmod 755 /usr/local/bin/ras-update && /usr/local/bin/ras-update'"
}
