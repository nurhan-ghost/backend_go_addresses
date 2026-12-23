package address

import (
	"encoding/json"

	"Backend_2/internal/infra/postgres/sqlc"
)

type AddressesResponse struct {
	Addresses []sqlc.Address `json:"addresses"`
}

type CreateAddressRequest struct {
	Country      string  `json:"country"`
	City         string  `json:"city"`
	AddressLine1 string  `json:"address_line_1"`
	AddressLine2 *string `json:"address_line_2"`
	AddressLine3 *string `json:"address_line_3"`
	PostalCode   *string `json:"postal_code"`
	Type         string  `json:"type"`
}

// NullableField различает три состояния JSON-поля при PATCH:
// поле не передано (Set == false), передан null (Set == true, Value == nil) или передано значение.
type NullableField[T any] struct {
	Set   bool
	Value *T
}

func (f *NullableField[T]) UnmarshalJSON(data []byte) error {
	f.Set = true
	if string(data) == "null" {
		f.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	f.Value = &v
	return nil
}

type UpdateAddressRequest struct {
	Country      *string               `json:"country"`
	City         *string               `json:"city"`
	AddressLine1 *string               `json:"address_line_1"`
	AddressLine2 NullableField[string] `json:"address_line_2"`
	AddressLine3 NullableField[string] `json:"address_line_3"`
	PostalCode   NullableField[string] `json:"postal_code"`
	Type         *string               `json:"type"`
}

type ListAddressesQuery struct {
	Search   string `query:"search"`
	City     string `query:"city"`
	Country  string `query:"country"`
	Type     string `query:"type"`
	IsActive *bool  `query:"is_active"`
	Page     int32  `query:"page"`
	PageSize int32  `query:"page_size"`
}
