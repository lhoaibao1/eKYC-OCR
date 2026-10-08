# Release

Release states used by Control: DRAFT → CANDIDATE → APPROVED → PUBLISHED → RETIRED.

Channels: INTERNAL, UAT, DEMO, PARTNER. PARTNER is not released.

Artifacts are tar.gz, one per release, SHA-256 stored, Ed25519 signature from the Control signing key. The private key is not in git. Download checks license, instance, channel and entitlement. See `docs/SECURITY.md` and `docs/RELEASE-RUNBOOK.md`.

Installer and rollback code exist from the 1.0.1 lifecycle work. They have not been re-run against the current dirty tree. Do not tag this tree. Do not publish Partner.
