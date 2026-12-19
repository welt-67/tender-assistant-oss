-- Dev-only credentials; never reuse them elsewhere.
CREATE ROLE tender LOGIN PASSWORD 'tender';
CREATE DATABASE tender OWNER tender;
CREATE DATABASE tender_test OWNER tender;
