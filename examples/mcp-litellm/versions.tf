terraform {
  required_version = ">= 1.11.0"

  required_providers {
    litellm = {
      source  = "BerriAI/litellm"
      version = "1.116.0"
    }
  }

  # State and plan are encrypted with a passphrase from the environment
  # (TF_VAR_state_passphrase). The passphrase is never committed or printed.
  encryption {
    key_provider "pbkdf2" "local" {
      passphrase = var.state_passphrase
    }
    method "aes_gcm" "local" {
      keys = key_provider.pbkdf2.local
    }
    state {
      method   = method.aes_gcm.local
      enforced = true
    }
    plan {
      method   = method.aes_gcm.local
      enforced = true
    }
  }
}
