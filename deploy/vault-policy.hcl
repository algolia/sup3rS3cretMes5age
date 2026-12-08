# Least-privilege HashiCorp Vault policy for sup3rS3cretMes5age.
#
# Never run sup3rS3cretMes5age with a Vault root token or in Vault dev mode
# outside local development. Attach this policy (together with Vault's built-in
# "default" policy) to a dedicated service token:
#
#   vault policy write sup3rs3cretmes5age deploy/vault-policy.hcl
#   vault token create -policy=sup3rs3cretmes5age -period=720h
#
# Note: Vault's built-in "default" policy already grants:
#   - auth/token/lookup-self (read)
#   - auth/token/renew-self (update)
#   - sys/capabilities-self (update)
#   - cubbyhole/* (create, read, update, delete, list) — scoped to each token's
#     own cubbyhole, which one-time child tokens inherit automatically.

# Mint short-lived, two-use one-time tokens for each stored secret.
path "auth/token/create" {
  capabilities = ["update"]
}

# Renew the service token's own lease when renewable.
path "auth/token/renew-self" {
  capabilities = ["update"]
}

# Store and retrieve secrets under the default cubbyhole/ prefix.
# If you customize SUPERSECRETMESSAGE_VAULT_PREFIX, update this path to match.
path "cubbyhole/*" {
  capabilities = ["create", "read", "update"]
}
