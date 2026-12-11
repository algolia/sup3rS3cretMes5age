# Least-privilege HashiCorp Vault policy for sup3rS3cretMes5age.
#
# Never run sup3rS3cretMes5age with a Vault root token or in Vault dev mode
# outside local development. Attach this policy (together with Vault's built-in
# "default" policy) to a dedicated service token:
#
#   vault policy write sup3rs3cretmes5age deploy/vault-policy.hcl
#   vault token create -policy=sup3rs3cretmes5age -period=720h -orphan
#
# The stock "default" policy grants lookup-self, renew-self, capabilities-self
# and access to each token's own cubbyhole. If you customize that policy or
# SUPERSECRETMESSAGE_VAULT_PREFIX, check the permissions listed in README.md.

# Mint short-lived, two-use one-time tokens for each stored secret.
path "auth/token/create" {
  capabilities = ["update"]
}
