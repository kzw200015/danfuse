-- name: GetCatalogSourceAPIKey :one
SELECT
    cs.kind,
    jf.api_key AS jellyfin_api_key
FROM catalog_source_settings cs
LEFT JOIN catalog_source_jellyfin_settings jf
       ON jf.catalog_source_id = cs.id
WHERE cs.id = 1;

-- name: UpdateCatalogSourceKind :exec
UPDATE catalog_source_settings
SET kind = $1, updated_at = $2
WHERE id = 1;

-- name: DeleteCatalogSourceJellyfin :exec
DELETE FROM catalog_source_jellyfin_settings
WHERE catalog_source_id = 1;

-- name: UpsertCatalogSourceJellyfin :exec
INSERT INTO catalog_source_jellyfin_settings (
    catalog_source_id,
    kind,
    url,
    public_url,
    api_key,
    libraries,
    list_timeout_ms,
    poster_timeout_ms,
    updated_at
)
VALUES (1, 'jellyfin', $1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (catalog_source_id) DO UPDATE
SET kind = EXCLUDED.kind,
    url = EXCLUDED.url,
    public_url = EXCLUDED.public_url,
    api_key = EXCLUDED.api_key,
    libraries = EXCLUDED.libraries,
    list_timeout_ms = EXCLUDED.list_timeout_ms,
    poster_timeout_ms = EXCLUDED.poster_timeout_ms,
    updated_at = EXCLUDED.updated_at;
