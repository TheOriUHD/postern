-- Zero-access phase 2 (docs/dev/ZERO-ACCESS.md): each device's P-256 public key (pushes are
-- sealed to it), and the account key passed from the approving device to a newly paired one.
ALTER TABLE devices ADD COLUMN public_key BLOB;
ALTER TABLE pairing_claims ADD COLUMN public_key BLOB;
ALTER TABLE pairing_claims ADD COLUMN sealed_account_key BLOB;
