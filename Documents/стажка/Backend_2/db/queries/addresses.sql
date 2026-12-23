-- name: GetAddressByID :one
SELECT * FROM addresses
WHERE id = $1
  AND organization_id = $2
  AND deleted_at IS NULL;

-- name: GetAddressByIDForUpdate :one
SELECT * FROM addresses
WHERE id = $1
  AND organization_id = $2
  AND deleted_at IS NULL
FOR UPDATE;

-- name: HasNextAddressVersion :one
SELECT EXISTS (
    SELECT 1 FROM addresses
    WHERE organization_id = $1
      AND parent_id = $2
) AS exists;

-- name: OrgHasAddresses :one
SELECT EXISTS (
    SELECT 1 FROM addresses
    WHERE organization_id = $1
      AND deleted_at IS NULL
) AS exists;

-- name: ListAddresses :many
SELECT * FROM addresses a
WHERE a.organization_id = $1
  AND a.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1
      FROM addresses newer
      WHERE newer.organization_id = a.organization_id
        AND newer.parent_id = a.id::text
  )
  AND (sqlc.narg('city')::varchar IS NULL OR a.city = sqlc.narg('city'))
  AND (sqlc.narg('country')::varchar IS NULL OR a.country = sqlc.narg('country'))
  AND (sqlc.narg('type')::varchar IS NULL OR a.type::text = sqlc.narg('type'))
  AND (sqlc.narg('is_active')::boolean IS NULL OR a.is_active = sqlc.narg('is_active'))
  AND (
      sqlc.narg('search')::varchar IS NULL
      OR a.address_line_1 ILIKE '%' || sqlc.narg('search') || '%' ESCAPE '\'
      OR a.address_line_2 ILIKE '%' || sqlc.narg('search') || '%' ESCAPE '\'
      OR a.address_line_3 ILIKE '%' || sqlc.narg('search') || '%' ESCAPE '\'
  )
ORDER BY a.created_at DESC, a.id DESC
LIMIT $2 OFFSET $3;

-- name: InsertAddress :one
INSERT INTO addresses (
    version,
    parent_id,
    organization_id,
    country,
    city,
    address_line_1,
    address_line_2,
    address_line_3,
    is_active,
    is_primary,
    type,
    postal_code
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING *;

-- name: UpdateAddressInPlace :one
UPDATE addresses
SET country = $3,
    city = $4,
    address_line_1 = $5,
    address_line_2 = $6,
    address_line_3 = $7,
    postal_code = $8,
    type = $9,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND organization_id = $2
  AND deleted_at IS NULL
RETURNING *;

-- name: ResetPrimaryAddressesForOrg :exec
UPDATE addresses
SET is_primary = FALSE,
    updated_at = CURRENT_TIMESTAMP
WHERE organization_id = $1
  AND is_primary = TRUE
  AND deleted_at IS NULL;

-- name: SetAddressPrimary :one
UPDATE addresses
SET is_primary = TRUE,
    is_active = TRUE,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND organization_id = $2
  AND deleted_at IS NULL
RETURNING *;

-- name: DeactivateAddress :exec
UPDATE addresses
SET is_primary = FALSE,
    is_active = FALSE,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND organization_id = $2;

-- name: SoftDeleteAddress :one
UPDATE addresses
SET deleted_at = CURRENT_TIMESTAMP,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
  AND organization_id = $2
  AND deleted_at IS NULL
RETURNING *;