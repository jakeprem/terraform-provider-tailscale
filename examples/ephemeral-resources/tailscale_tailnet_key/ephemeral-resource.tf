# A new auth key is created every time Terraform needs this value, including
# during `terraform plan`. The key is never written to the plan or the state,
# and Terraform does not delete it, so keep the expiry short.
ephemeral "tailscale_tailnet_key" "sample_key" {
  reusable      = false
  ephemeral     = true
  preauthorized = true
  expiry        = 900
  tags          = ["tag:server"]
  description   = "Sample key"
}

# Ephemeral values can only be used where Terraform will not persist them, such
# as a write-only argument on another resource. The AWS resource below is only
# an illustration; any provider's write-only arguments work the same way.
resource "aws_secretsmanager_secret_version" "tailscale_auth_key" {
  secret_id                = aws_secretsmanager_secret.tailscale_auth_key.id
  secret_string_wo         = ephemeral.tailscale_tailnet_key.sample_key.key
  secret_string_wo_version = 1
}
