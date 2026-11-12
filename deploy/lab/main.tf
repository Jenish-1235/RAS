# A lab shaped like a team that hosts everything itself: self-hosted GitLab
# with its runner and registry, and two machines that run Docker and systemd
# the way bare metal does. RAS itself is the server in ../aws.
#
# Nothing secret passes through Terraform or its state. GitLab makes its own
# root password on the machine, and tokens are created there by hand.
#
# There is no SSH. Shell access is through Systems Manager, which stands in
# for the operator's console on real hardware.

terraform {
  required_version = ">= 1.6"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
}

provider "aws" {
  profile = var.profile
  region  = var.region
  default_tags { tags = { project = "ras-lab" } }
}

variable "profile" {
  type    = string
  default = "jenu-sandbox"
}

variable "region" {
  type    = string
  default = "ap-south-1"
}

data "aws_vpc" "default" { default = true }
data "aws_ssm_parameter" "ubuntu" {
  name = "/aws/service/canonical/ubuntu/server/24.04/stable/current/arm64/hvm/ebs-gp3/ami-id"
}

locals {
  machines = {
    # GitLab asks for 8 GB by itself; the runner's builds share this machine.
    gitlab = { type = "t4g.xlarge", disk = 60, boot = "gitlab" }
    # Production: two machines, released to one at a time.
    host-1 = { type = "t4g.small", disk = 20, boot = "host" }
    host-2 = { type = "t4g.small", disk = 20, boot = "host" }
    # The stages a build passes through before production. They are the
    # one-machine stages, so services that keep data live here: room for
    # the larger systems the lab releases.
    staging = { type = "t4g.large", disk = 20, boot = "host" }
    canary  = { type = "t4g.large", disk = 20, boot = "host" }
    # One machine that is a Kubernetes cluster (k3s), to release to. RAS
    # reaches its API inside the network, so it has no address of its own.
    k8s = { type = "t4g.medium", disk = 30, boot = "k8s", address = false }
  }
  addressed = { for name, machine in local.machines : name => machine if lookup(machine, "address", true) }
  # A public IP as a hostname, so each machine can get a real certificate
  # without owning a domain: 13.200.1.2 becomes 13-200-1-2.sslip.io.
  names = { for name, ip in aws_eip.lab : name => "${replace(ip.public_ip, ".", "-")}.sslip.io" }
}

# ---- what the machines are allowed to do: be reached by Systems Manager ----

resource "aws_iam_role" "lab" {
  name = "ras-lab"
  assume_role_policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "ec2.amazonaws.com" } }]
  })
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.lab.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "lab" {
  name = "ras-lab"
  role = aws_iam_role.lab.name
}

# ---- the network ----

resource "aws_security_group" "lab" {
  name        = "ras-lab"
  description = "GitLab, its registry, and the services the hosts run"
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
  ingress {
    description = "Container registry of GitLab"
    from_port   = 5050
    to_port     = 5050
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  ingress {
    description = "The Kubernetes API, from inside the network only"
    from_port   = 6443
    to_port     = 6443
    protocol    = "tcp"
    cidr_blocks = [data.aws_vpc.default.cidr_block]
  }
  ingress {
    description = "Machines of the lab to each other"
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    self        = true
  }
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

# ---- the machines ----

resource "aws_eip" "lab" {
  for_each = local.addressed
  domain   = "vpc"
  tags     = { Name = "ras-lab-${each.key}" }
}

resource "aws_instance" "lab" {
  for_each               = local.machines
  ami                    = data.aws_ssm_parameter.ubuntu.value
  instance_type          = each.value.type
  iam_instance_profile   = aws_iam_instance_profile.lab.name
  vpc_security_group_ids = [aws_security_group.lab.id]

  metadata_options {
    http_tokens = "required"
  }
  root_block_device {
    volume_size = each.value.disk
    volume_type = "gp3"
    encrypted   = true
  }

  user_data = templatefile("${path.module}/${each.value.boot}.sh.tftpl", {
    host = lookup(local.names, each.key, each.key)
  })

  tags       = { Name = "ras-lab-${each.key}" }
  depends_on = [aws_iam_role_policy_attachment.ssm]

  # A machine keeps its data: neither a newer image nor a changed boot script
  # replaces it.
  lifecycle {
    ignore_changes = [ami, user_data]
  }
}

resource "aws_eip_association" "lab" {
  for_each      = local.addressed
  instance_id   = aws_instance.lab[each.key].id
  allocation_id = aws_eip.lab[each.key].id
}

output "gitlab_url" {
  value = "https://${local.names["gitlab"]}"
}

output "registry" {
  value = "${local.names["gitlab"]}:5050"
}

output "hosts" {
  value = { for name, _ in local.addressed : name => local.names[name] if name != "gitlab" }
}

output "instances" {
  value = { for name, machine in aws_instance.lab : name => machine.id }
}
