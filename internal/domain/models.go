package domain

import "time"

type Stock struct {
	WarehouseID int64 `json:"warehouse_id"`
	ProductID   int64 `json:"product_id"`
	Physical    int64 `json:"physical_quantity"`
	Reserved    int64 `json:"reserved_quantity"`
	Available   int64 `json:"available_quantity"`
}

type Item struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}

type Reservation struct {
	ID          string    `json:"id"`
	WarehouseID int64     `json:"warehouse_id"`
	Status      string    `json:"status"`
	Items       []Item    `json:"items"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}
