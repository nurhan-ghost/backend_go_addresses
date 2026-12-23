-- name: GetUsersWithAddress :many
SELECT 
    u.id,
    u.first_name,
    u.last_name,
    u.email,
    u.phone,
    u.address_id,
    a.country,
    a.city,
    a.address_line_1,
    a.address_line_2,
    a.postal_code
FROM users u
LEFT JOIN addresses a ON u.address_id = a.id AND a.deleted_at IS NULL
ORDER BY u.created_at DESC;

-- name: GetUserByID :one
SELECT 
    u.id,
    u.first_name,
    u.last_name,
    u.email,
    u.phone,
    u.address_id,
    a.country,
    a.city,
    a.address_line_1,
    a.address_line_2,
    a.postal_code
FROM users u
LEFT JOIN addresses a ON u.address_id = a.id AND a.deleted_at IS NULL
WHERE u.id = $1;

-- name: CreateAddress :one
INSERT INTO addresses (
    organization_id,
    country,
    city,
    address_line_1,
    address_line_2,
    is_active,
    is_primary,
    type,
    postal_code
) VALUES (
    $1, $2, $3, $4, $5, TRUE, TRUE, 'ORGANIZATION', $6
)
RETURNING *;

-- name: UpdateUserAddress :one
UPDATE users
SET address_id = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;
