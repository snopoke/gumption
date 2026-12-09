-- name: ServerVersionNum :one
-- The server's version as an integer, e.g. 180001 for 18.1.
SELECT current_setting('server_version_num')::int AS version_num;
