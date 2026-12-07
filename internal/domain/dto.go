package domain

import "encoding/json"

// SearchTarget — целевой индекс для поиска.
// POLICY — полисы (2-этапный), CUSTOMER — только клиенты, DOCUMENT — только документы.
type SearchTarget string

const (
	TargetPolicy   SearchTarget = "POLICY"
	TargetCustomer SearchTarget = "CUSTOMER"
	TargetDocument SearchTarget = "DOCUMENT"
)

// PersonRole — роль искомого лица относительно полиса.
type PersonRole string

const (
	RoleInsurer PersonRole = "INSURER"
	RoleInsured PersonRole = "INSURED"
	RoleOwner   PersonRole = "OWNER"
	RoleDriver  PersonRole = "DRIVER"
)

// SearchKeys — ключи поиска. Стратегии активируются по заполненным полям.
type SearchKeys struct {
	PolicyNumber       string     `json:"policyNumber,omitempty"`
	VIN                string     `json:"vin,omitempty"`
	LicensePlate       string     `json:"licensePlate,omitempty"`
	ClientProfileID    string     `json:"clientProfileId,omitempty"`
	PassportNumber     string     `json:"passportNumber,omitempty"`
	PassportSeries     string     `json:"passportSeries,omitempty"`
	PassportNumberOnly string     `json:"passportNumberOnly,omitempty"`
	FullNumber         string     `json:"fullNumber,omitempty"`
	DocType            string     `json:"docType,omitempty"`
	PersonRole         PersonRole `json:"personRole,omitempty"`
	LastName           string     `json:"lastName,omitempty"`
	FirstName          string     `json:"firstName,omitempty"`
	Patronymic         string     `json:"patronymic,omitempty"`
	ProductCode        string     `json:"productCode,omitempty"`
	Status             string     `json:"status,omitempty"`
	DateFrom           string     `json:"dateFrom,omitempty"`
	DateTo             string     `json:"dateTo,omitempty"`
}

// SearchRequest — входящий запрос поиска.
type SearchRequest struct {
	QueryID    string       `json:"queryId"`
	SearchKeys SearchKeys   `json:"searchKeys"`
	Target     SearchTarget `json:"target,omitempty"`
	Pagination Pagination   `json:"pagination,omitempty"`
	Sort       Sort         `json:"sort,omitempty"`
}

// Pagination — пагинация.
type Pagination struct {
	Page int `json:"page"`
	Size int `json:"size"`
}

// Sort — сортировка.
type Sort struct {
	Field     string `json:"field,omitempty"`
	Direction string `json:"direction,omitempty"`
}

// SearchResponse — блочный ответ поискового движка.
type SearchResponse struct {
	QueryID         string                 `json:"queryId"`
	ExecutionTimeMs int64                  `json:"executionTimeMs"`
	Results         map[string]ResultBlock `json:"results"`
}

// ResultBlock — блок результатов по одной сущности/индексу.
type ResultBlock struct {
	Total int64             `json:"total"`
	Page  int               `json:"page"`
	Size  int               `json:"size"`
	Items []json.RawMessage `json:"items" swaggertype:"array,object"`
}
