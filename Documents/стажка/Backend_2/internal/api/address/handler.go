package address

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"Backend_2/internal/infra/postgres/sqlc"
)

var (
	errAddressNotFound     = errors.New("ADDRESSES.NOT_FOUND")
	errVersionOutdated     = errors.New("ADDRESSES.VERSION_OUTDATED")
	errCannotDeletePrimary = errors.New("ADDRESSES.CANNOT_DELETE_PRIMARY_ADDRESS")
)

type Handler struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewHandler(pool *pgxpool.Pool, queries *sqlc.Queries) *Handler {
	return &Handler{
		pool:    pool,
		queries: queries,
	}
}

func (h *Handler) RegisterRoutes(g *echo.Group) {
	g.POST("", h.Create)
	g.POST("/:id/versions", h.CreateNewVersion)
	g.GET("", h.List)
	g.GET("/:id", h.GetByID)
	g.PATCH("/:id", h.Update)
	g.PATCH("/:id/primary", h.SetPrimary)
	g.DELETE("/:id", h.Delete)
}

func (h *Handler) getOrganizationID(c echo.Context) (string, error) {
	orgID := strings.TrimSpace(c.Request().Header.Get("X-Organization-ID"))
	if orgID == "" {
		return "", echo.NewHTTPError(http.StatusUnauthorized, map[string]string{
			"error": "AUTH.UNAUTHORIZED: X-Organization-ID header is required",
		})
	}
	return orgID, nil
}

func parseUUIDParam(c echo.Context, name string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(c.Param(name))
	if err != nil {
		return pgtype.UUID{}, echo.NewHTTPError(http.StatusBadRequest, map[string]string{
			"error": "invalid uuid parameter: " + name,
		})
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func parseAddressType(raw string) (sqlc.AddressesTypeEnum, error) {
	if raw == "" {
		return sqlc.AddressesTypeEnumORGANIZATION, nil
	}
	t := sqlc.AddressesTypeEnum(strings.ToUpper(raw))
	if t != sqlc.AddressesTypeEnumORGANIZATION {
		return "", errors.New("invalid address type: expected ORGANIZATION")
	}
	return t, nil
}

// getCurrentVersion проверяет существование адреса и отсутствие более свежей версии под блокировкой строки.
func (h *Handler) getCurrentVersion(c echo.Context, qtx *sqlc.Queries, id pgtype.UUID, orgID string) (sqlc.Address, error) {
	ctx := c.Request().Context()

	addr, err := qtx.GetAddressByIDForUpdate(ctx, sqlc.GetAddressByIDForUpdateParams{
		ID:             id,
		OrganizationID: orgID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Address{}, errAddressNotFound
		}
		return sqlc.Address{}, err
	}

	idStr := uuid.UUID(addr.ID.Bytes).String()
	hasNext, err := qtx.HasNextAddressVersion(ctx, sqlc.HasNextAddressVersionParams{
		OrganizationID: orgID,
		ParentID:       &idStr,
	})
	if err != nil {
		return sqlc.Address{}, err
	}
	if hasNext {
		return sqlc.Address{}, errVersionOutdated
	}

	return addr, nil
}

func handleDomainError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, errAddressNotFound):
		return c.JSON(http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, errVersionOutdated), errors.Is(err, errCannotDeletePrimary):
		return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

// POST /addresses — создание первой версии адреса организации
func (h *Handler) Create(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	var req CreateAddressRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid payload"})
	}
	if strings.TrimSpace(req.Country) == "" || strings.TrimSpace(req.City) == "" || strings.TrimSpace(req.AddressLine1) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "country, city and address_line_1 are required"})
	}

	addrType, err := parseAddressType(req.Type)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	ctx := c.Request().Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	hasAddresses, err := qtx.OrgHasAddresses(ctx, orgID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	created, err := qtx.InsertAddress(ctx, sqlc.InsertAddressParams{
		Version:        1,
		ParentID:       nil,
		OrganizationID: orgID,
		Country:        strings.TrimSpace(req.Country),
		City:           strings.TrimSpace(req.City),
		AddressLine1:   strings.TrimSpace(req.AddressLine1),
		AddressLine2:   req.AddressLine2,
		AddressLine3:   req.AddressLine3,
		IsActive:       true,
		IsPrimary:      !hasAddresses,
		Type:           addrType,
		PostalCode:     req.PostalCode,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	if err := tx.Commit(ctx); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusCreated, AddressesResponse{
		Addresses: []sqlc.Address{created},
	})
}

// POST /addresses/:id/versions — выпуск новой версии адреса с деактивацией предыдущей
func (h *Handler) CreateNewVersion(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}

	var req UpdateAddressRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid payload"})
	}

	ctx := c.Request().Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	current, err := h.getCurrentVersion(c, qtx, id, orgID)
	if err != nil {
		return handleDomainError(c, err)
	}

	country := current.Country
	if req.Country != nil {
		country = strings.TrimSpace(*req.Country)
	}
	city := current.City
	if req.City != nil {
		city = strings.TrimSpace(*req.City)
	}
	line1 := current.AddressLine1
	if req.AddressLine1 != nil {
		line1 = strings.TrimSpace(*req.AddressLine1)
	}
	line2 := current.AddressLine2
	if req.AddressLine2.Set {
		line2 = req.AddressLine2.Value
	}
	line3 := current.AddressLine3
	if req.AddressLine3.Set {
		line3 = req.AddressLine3.Value
	}
	postalCode := current.PostalCode
	if req.PostalCode.Set {
		postalCode = req.PostalCode.Value
	}
	addrType := current.Type
	if req.Type != nil {
		addrType, err = parseAddressType(*req.Type)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
		}
	}

	if err := qtx.DeactivateAddress(ctx, sqlc.DeactivateAddressParams{
		ID:             current.ID,
		OrganizationID: orgID,
	}); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	parentIDStr := uuid.UUID(current.ID.Bytes).String()
	next, err := qtx.InsertAddress(ctx, sqlc.InsertAddressParams{
		Version:        current.Version + 1,
		ParentID:       &parentIDStr,
		OrganizationID: orgID,
		Country:        country,
		City:           city,
		AddressLine1:   line1,
		AddressLine2:   line2,
		AddressLine3:   line3,
		IsActive:       current.IsActive,
		IsPrimary:      current.IsPrimary,
		Type:           addrType,
		PostalCode:     postalCode,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	if err := tx.Commit(ctx); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusCreated, AddressesResponse{
		Addresses: []sqlc.Address{next},
	})
}

// GET /addresses — список последних версий адресов организации с фильтрацией и пагинацией
func (h *Handler) List(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	var q ListAddressesQuery
	if err := c.Bind(&q); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid query parameters"})
	}

	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 100 {
		q.PageSize = 20
	}

	params := sqlc.ListAddressesParams{
		OrganizationID: orgID,
		Limit:          q.PageSize,
		Offset:         (q.Page - 1) * q.PageSize,
		IsActive:       q.IsActive,
	}

	if v := strings.TrimSpace(q.City); v != "" {
		params.City = &v
	}
	if v := strings.TrimSpace(q.Country); v != "" {
		params.Country = &v
	}
	if v := strings.TrimSpace(q.Type); v != "" {
		upper := strings.ToUpper(v)
		params.Type = &upper
	}
	if v := strings.TrimSpace(q.Search); v != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
		params.Search = &escaped
	}

	items, err := h.queries.ListAddresses(c.Request().Context(), params)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if items == nil {
		items = []sqlc.Address{}
	}

	return c.JSON(http.StatusOK, AddressesResponse{
		Addresses: items,
	})
}

// GET /addresses/:id — получение одного адреса по ID
func (h *Handler) GetByID(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}

	item, err := h.queries.GetAddressByID(c.Request().Context(), sqlc.GetAddressByIDParams{
		ID:             id,
		OrganizationID: orgID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return c.JSON(http.StatusNotFound, map[string]string{"error": errAddressNotFound.Error()})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, AddressesResponse{
		Addresses: []sqlc.Address{item},
	})
}

// PATCH /addresses/:id — исправление опечаток без смены версии
func (h *Handler) Update(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}

	var req UpdateAddressRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid payload"})
	}

	ctx := c.Request().Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	current, err := h.getCurrentVersion(c, qtx, id, orgID)
	if err != nil {
		return handleDomainError(c, err)
	}

	country := current.Country
	if req.Country != nil {
		country = strings.TrimSpace(*req.Country)
	}
	city := current.City
	if req.City != nil {
		city = strings.TrimSpace(*req.City)
	}
	line1 := current.AddressLine1
	if req.AddressLine1 != nil {
		line1 = strings.TrimSpace(*req.AddressLine1)
	}
	line2 := current.AddressLine2
	if req.AddressLine2.Set {
		line2 = req.AddressLine2.Value
	}
	line3 := current.AddressLine3
	if req.AddressLine3.Set {
		line3 = req.AddressLine3.Value
	}
	postalCode := current.PostalCode
	if req.PostalCode.Set {
		postalCode = req.PostalCode.Value
	}
	addrType := current.Type
	if req.Type != nil {
		addrType, err = parseAddressType(*req.Type)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
		}
	}

	updated, err := qtx.UpdateAddressInPlace(ctx, sqlc.UpdateAddressInPlaceParams{
		ID:             current.ID,
		OrganizationID: orgID,
		Country:        country,
		City:           city,
		AddressLine1:   line1,
		AddressLine2:   line2,
		AddressLine3:   line3,
		PostalCode:     postalCode,
		Type:           addrType,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	if err := tx.Commit(ctx); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, AddressesResponse{
		Addresses: []sqlc.Address{updated},
	})
}

// PATCH /addresses/:id/primary — назначить адрес основным
func (h *Handler) SetPrimary(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}

	ctx := c.Request().Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	addr, err := h.getCurrentVersion(c, qtx, id, orgID)
	if err != nil {
		return handleDomainError(c, err)
	}

	if addr.IsPrimary && addr.IsActive {
		return c.JSON(http.StatusOK, AddressesResponse{
			Addresses: []sqlc.Address{addr},
		})
	}

	if !addr.IsPrimary {
		if err := qtx.ResetPrimaryAddressesForOrg(ctx, orgID); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
	}

	saved, err := qtx.SetAddressPrimary(ctx, sqlc.SetAddressPrimaryParams{
		ID:             addr.ID,
		OrganizationID: orgID,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	if err := tx.Commit(ctx); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, AddressesResponse{
		Addresses: []sqlc.Address{saved},
	})
}

// DELETE /addresses/:id — мягкое удаление неосновного адреса
func (h *Handler) Delete(c echo.Context) error {
	orgID, err := h.getOrganizationID(c)
	if err != nil {
		return err
	}

	id, err := parseUUIDParam(c, "id")
	if err != nil {
		return err
	}

	ctx := c.Request().Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	addr, err := h.getCurrentVersion(c, qtx, id, orgID)
	if err != nil {
		return handleDomainError(c, err)
	}

	if addr.IsPrimary {
		return handleDomainError(c, errCannotDeletePrimary)
	}

	deleted, err := qtx.SoftDeleteAddress(ctx, sqlc.SoftDeleteAddressParams{
		ID:             addr.ID,
		OrganizationID: orgID,
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	if err := tx.Commit(ctx); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, AddressesResponse{
		Addresses: []sqlc.Address{deleted},
	})
}
