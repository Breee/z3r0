output "user_id" {
  description = "ID of the non-admin example user; input to mint-example-key.sh"
  value       = litellm_user.mcp_example.user_id
}
