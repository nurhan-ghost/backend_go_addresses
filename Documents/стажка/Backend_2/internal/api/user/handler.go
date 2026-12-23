package user

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v4"

	"Backend_2/internal/infra/postgres/sqlc"
)

type Handler struct {
	queries *sqlc.Queries
}

func NewHandler(queries *sqlc.Queries) *Handler {
	return &Handler{queries: queries}
}

func (h *Handler) RegisterRoutes(g *echo.Group) {
	g.GET("", h.List)
	g.GET("/:id", h.GetByID)
	g.POST("/:id/address", h.CreateAndAssignAddress)
}

func (h *Handler) List(c echo.Context) error {
	users, err := h.queries.GetUsersWithAddress(c.Request().Context())
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, users)
}

func (h *Handler) GetByID(c echo.Context) error {
	parsedUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid user uuid"})
	}

	pgID := pgtype.UUID{Bytes: parsedUUID, Valid: true}
	user, err := h.queries.GetUserByID(c.Request().Context(), pgID)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "user not found"})
	}

	return c.JSON(http.StatusOK, user)
}

type AssignAddressRequest struct {
	OrganizationID string  `json:"organization_id"`
	Country        string  `json:"country"`
	City           string  `json:"city"`
	AddressLine1   string  `json:"address_line_1"`
	AddressLine2   *string `json:"address_line_2"`
	PostalCode     *string `json:"postal_code"`
}

func (h *Handler) CreateAndAssignAddress(c echo.Context) error {
	parsedUserUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid user uuid"})
	}

	var req AssignAddressRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid payload"})
	}

	ctx := c.Request().Context()

	addr, err := h.queries.CreateAddress(ctx, sqlc.CreateAddressParams{
		OrganizationID: req.OrganizationID,
		Country:        req.Country,
		City:           req.City,
		AddressLine1:   req.AddressLine1,
		AddressLine2:   req.AddressLine2,
		PostalCode:     req.PostalCode,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	updatedUser, err := h.queries.UpdateUserAddress(ctx, sqlc.UpdateUserAddressParams{
		ID:        pgtype.UUID{Bytes: parsedUserUUID, Valid: true},
		AddressID: addr.ID,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"user":    updatedUser,
		"address": addr,
	})
}
