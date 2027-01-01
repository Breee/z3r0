provider "litellm" {
  api_base = var.litellm_url
  api_key  = var.litellm_master_key
}

# Non-admin owner for the example key. Admin-owned keys are not subject to
# require_key_mcp_access_defined, so the example key must belong to this user.
resource "litellm_user" "mcp_example" {
  user_email = var.example_user_email
  user_role  = "internal_user"
  models     = []
}

# Grafana MCP backend (k8s/grafana + mcp-grafana). Its own identity is a Grafana
# Viewer service account; the token is write-only and never in state.
resource "litellm_mcp_server" "grafana" {
  server_name  = "grafana"
  alias        = "grafana"
  description  = "Grafana (read-only MCP, Viewer service account)"
  url          = "http://mcp-grafana.grafana.svc.cluster.local:8000/mcp"
  transport    = "http"
  auth_type    = "bearer_token"
  auth_value_wo         = var.grafana_token
  auth_value_wo_version = 1
  allowed_tools = [
    "search_dashboards",
    "list_datasources",
    "query_prometheus",
  ]
}

# Kubernetes MCP backend (stack k8s/kubernetes-mcp). Identity is its own
# ServiceAccount with view-only RoleBindings; no bearer token is needed.
resource "litellm_mcp_server" "kubernetes" {
  server_name = "kubernetes"
  alias       = "kubernetes"
  description = "Kubernetes (read-only MCP, view RBAC, Secrets denied)"
  url         = var.kubernetes_mcp_url
  transport   = "http"
  auth_type   = "none"
  allowed_tools = [
    "pods_list_in_namespace",
    "namespaces_list",
  ]
}
