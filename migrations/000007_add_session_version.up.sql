-- Every token holds the session version that its account had at that moment, and the server
-- refuses a token with another version. So a new version ends every sign-in of the account.
-- Tokens without a version were issued before this migration and count as version 0.
ALTER TABLE users ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;
