-- Password login and forced first-login password change.
-- Passwords are stored as bcrypt hashes; plaintext is never persisted.

alter table users
  add column if not exists password_hash text,
  add column if not exists must_change_password boolean not null default false,
  add column if not exists password_changed_at timestamptz;
