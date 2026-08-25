package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

type App struct{ db *sql.DB }
type StockRequest struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}
type StockResponse struct {
	WarehouseID int64 `json:"warehouse_id"`
	ProductID   int64 `json:"product_id"`
	Physical    int64 `json:"physical_quantity"`
	Reserved    int64 `json:"reserved_quantity"`
	Available   int64 `json:"available_quantity"`
}
type ItemRequest struct {
	ProductID int64 `json:"product_id"`
	Quantity  int64 `json:"quantity"`
}
type ReservationRequest struct {
	WarehouseID int64         `json:"warehouse_id"`
	Items       []ItemRequest `json:"items"`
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
type ErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://inventory:inventory@localhost:5432/inventory?sslmode=disable"
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal(err)
	}
	if err = db.Ping(); err != nil {
		log.Fatal(err)
	}
	app := &App{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("/warehouses/", app.warehouseHandler)
	mux.HandleFunc("/reservations", app.reservationsHandler)
	mux.HandleFunc("/reservations/", app.reservationHandler)
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, logging(mux)))
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	var e ErrorResponse
	e.Error.Code = code
	e.Error.Message = message
	writeJSON(w, status, e)
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func positive(n int64) bool { return n > 0 && n <= 1_000_000_000 }
func idFromPath(path, prefix string) (int64, bool) {
	s := strings.TrimPrefix(path, prefix)
	s = strings.Split(s, "/")[0]
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && n > 0
}

func (a *App) warehouseHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := idFromPath(r.URL.Path, "/warehouses/")
	if !ok {
		fail(w, 400, "INVALID_ID", "invalid warehouse id")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, fmt.Sprintf("/warehouses/%d", id))
	if r.Method == "POST" && rest == "/stock" {
		a.addStock(w, r, id)
		return
	}
	if r.Method == "GET" && strings.HasPrefix(rest, "/products/") && strings.HasSuffix(rest, "/stock") {
		p := strings.TrimSuffix(strings.TrimPrefix(rest, "/products/"), "/stock")
		pid, e := strconv.ParseInt(p, 10, 64)
		if e != nil || pid <= 0 {
			fail(w, 400, "INVALID_ID", "invalid product id")
			return
		}
		a.getStock(w, r, id, pid)
		return
	}
	fail(w, 404, "NOT_FOUND", "endpoint not found")
}
func (a *App) addStock(w http.ResponseWriter, r *http.Request, warehouse int64) {
	var req StockRequest
	if decode(r, &req) != nil || !positive(req.Quantity) || req.ProductID <= 0 {
		fail(w, 400, "INVALID_QUANTITY", "product_id and positive quantity are required")
		return
	}
	var out StockResponse
	err := withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error {
		q := `INSERT INTO stock(warehouse_id,product_id,physical_qty) VALUES($1,$2,$3) ON CONFLICT(warehouse_id,product_id) DO UPDATE SET physical_qty=stock.physical_qty+$3 RETURNING physical_qty,reserved_qty`
		if err := tx.QueryRowContext(ctx, q, warehouse, req.ProductID, req.Quantity).Scan(&out.Physical, &out.Reserved); err != nil {
			return err
		}
		out.WarehouseID = warehouse
		out.ProductID = req.ProductID
		out.Available = out.Physical - out.Reserved
		return nil
	})
	if err != nil {
		fail(w, 404, "NOT_FOUND_OR_INVALID", "warehouse or product does not exist")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}
func (a *App) getStock(w http.ResponseWriter, r *http.Request, warehouse, product int64) {
	var o StockResponse
	err := withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := expireForStock(ctx, tx, warehouse, product); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT physical_qty,reserved_qty FROM stock WHERE warehouse_id=$1 AND product_id=$2`, warehouse, product).Scan(&o.Physical, &o.Reserved)
	})
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "NOT_FOUND", "stock not found")
		return
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", err.Error())
		return
	}
	o.WarehouseID = warehouse
	o.ProductID = product
	o.Available = o.Physical - o.Reserved
	writeJSON(w, 200, o)
}

func (a *App) reservationsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 {
		fail(w, 400, "INVALID_IDEMPOTENCY_KEY", "Idempotency-Key is required")
		return
	}
	var req ReservationRequest
	if decode(r, &req) != nil || req.WarehouseID <= 0 || len(req.Items) == 0 {
		fail(w, 400, "INVALID_REQUEST", "warehouse_id and items are required")
		return
	}
	items := map[int64]int64{}
	for _, it := range req.Items {
		if it.ProductID <= 0 || !positive(it.Quantity) {
			fail(w, 400, "INVALID_QUANTITY", "all quantities must be positive")
			return
		}
		items[it.ProductID] += it.Quantity
	}
	normalized := []Item{}
	for p, q := range items {
		normalized = append(normalized, Item{p, q})
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].ProductID < normalized[j].ProductID })
	hashBytes, _ := json.Marshal(struct {
		W int64
		I []Item
	}{req.WarehouseID, normalized})
	hash := sha256.Sum256(hashBytes)
	id, err := newUUID()
	if err != nil {
		fail(w, 500, "INTERNAL_ERROR", err.Error())
		return
	}
	var out Reservation
	err = withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error {
		return createReservation(ctx, tx, id, key, hex.EncodeToString(hash[:]), req.WarehouseID, normalized, &out)
	})
	if err != nil {
		if errors.Is(err, errIdempotencyConflict) {
			fail(w, 409, "IDEMPOTENCY_CONFLICT", "same key was used with a different request")
			return
		}
		if errors.Is(err, errInsufficient) {
			fail(w, 409, "INSUFFICIENT_STOCK", "one or more products have insufficient stock")
			return
		}
		fail(w, 400, "CREATE_FAILED", err.Error())
		return
	}
	writeJSON(w, 201, out)
}

var errInsufficient = errors.New("insufficient stock")
var errIdempotencyConflict = errors.New("idempotency conflict")

func createReservation(ctx context.Context, tx *sql.Tx, id, key, hash string, wid int64, items []Item, out *Reservation) error {
	var oldID, oldHash string
	err := tx.QueryRowContext(ctx, `SELECT id::text,request_hash FROM reservations WHERE idempotency_key=$1 FOR UPDATE`, key).Scan(&oldID, &oldHash)
	if err == nil {
		if oldHash != hash {
			return errIdempotencyConflict
		}
		return loadReservation(ctx, tx, oldID, out)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, it := range items {
		var physical, reserved int64
		if err = tx.QueryRowContext(ctx, `SELECT physical_qty,reserved_qty FROM stock WHERE warehouse_id=$1 AND product_id=$2 FOR UPDATE`, wid, it.ProductID).Scan(&physical, &reserved); err != nil {
			return err
		}
		if physical-reserved < it.Quantity {
			return errInsufficient
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reservations(id,warehouse_id,status,idempotency_key,request_hash,created_at,expires_at) VALUES($1,$2,'pending',$3,$4,NOW(),NOW()+INTERVAL '15 minutes')`, id, wid, key, hash)
	if err != nil {
		return err
	}
	for _, it := range items {
		if _, err = tx.ExecContext(ctx, `INSERT INTO reservation_items(reservation_id,product_id,quantity) VALUES($1,$2,$3)`, id, it.ProductID, it.Quantity); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE stock SET reserved_qty=reserved_qty+$1 WHERE warehouse_id=$2 AND product_id=$3`, it.Quantity, wid, it.ProductID); err != nil {
			return err
		}
	}
	return loadReservation(ctx, tx, id, out)
}

func (a *App) reservationHandler(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/reservations/")
	parts := strings.Split(strings.Trim(id, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		fail(w, 400, "INVALID_ID", "invalid reservation id")
		return
	}
	if len(parts) == 1 && r.Method == "GET" {
		a.getReservation(w, r, parts[0])
		return
	}
	if len(parts) == 2 && r.Method == "POST" {
		a.transition(w, r, parts[0], parts[1])
		return
	}
	fail(w, 404, "NOT_FOUND", "endpoint not found")
}
func (a *App) getReservation(w http.ResponseWriter, r *http.Request, id string) {
	var out Reservation
	err := withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error { return expireIfNeeded(ctx, tx, id) })
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "NOT_FOUND", "reservation not found")
		return
	}
	err = withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error { return loadReservation(ctx, tx, id, &out) })
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "NOT_FOUND", "reservation not found")
		return
	}
	if err != nil {
		fail(w, 500, "DATABASE_ERROR", err.Error())
		return
	}
	writeJSON(w, 200, out)
}
func (a *App) transition(w http.ResponseWriter, r *http.Request, id, action string) {
	if action != "confirm" && action != "cancel" {
		fail(w, 404, "NOT_FOUND", "unknown transition")
		return
	}
	var out Reservation
	err := withTx(r.Context(), a.db, func(ctx context.Context, tx *sql.Tx) error {
		var status string
		var wid int64
		var exp time.Time
		if e := tx.QueryRowContext(ctx, `SELECT status,warehouse_id,expires_at FROM reservations WHERE id=$1::uuid FOR UPDATE`, id).Scan(&status, &wid, &exp); e != nil {
			return e
		}
		if status == "pending" && exp.UTC().Before(time.Now().UTC()) {
			if e := release(ctx, tx, id, wid, "expired"); e != nil {
				return e
			}
			status = "expired"
		}
		if action == "confirm" {
			if status == "confirmed" {
				return loadReservation(ctx, tx, id, &out)
			}
			if status != "pending" {
				return fmt.Errorf("cannot confirm reservation in %s state", status)
			}
			if _, e := tx.ExecContext(ctx, `UPDATE reservations SET status='confirmed',confirmed_at=NOW() WHERE id=$1::uuid`, id); e != nil {
				return e
			}
			if e := consume(ctx, tx, id, wid); e != nil {
				return e
			}
		} else {
			if status == "cancelled" {
				return loadReservation(ctx, tx, id, &out)
			}
			if status != "pending" {
				return fmt.Errorf("cannot cancel reservation in %s state", status)
			}
			if e := release(ctx, tx, id, wid, "cancelled"); e != nil {
				return e
			}
		}
		return loadReservation(ctx, tx, id, &out)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "NOT_FOUND", "reservation not found")
			return
		}
		fail(w, 409, "INVALID_TRANSITION", err.Error())
		return
	}
	writeJSON(w, 200, out)
}
func expireForStock(ctx context.Context, tx *sql.Tx, wid, product int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.id::text FROM reservations r JOIN reservation_items ri ON ri.reservation_id=r.id WHERE r.warehouse_id=$1 AND ri.product_id=$2 AND r.status='pending' AND r.expires_at <= NOW() FOR UPDATE OF r`, wid, product)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := release(ctx, tx, id, wid, "expired"); err != nil {
			return err
		}
	}
	return nil
}

func release(ctx context.Context, tx *sql.Tx, id string, wid int64, status string) error {
	rows, e := tx.QueryContext(ctx, `SELECT product_id,quantity FROM reservation_items WHERE reservation_id=$1::uuid`, id)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var p, q int64
		if e = rows.Scan(&p, &q); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE stock SET reserved_qty=reserved_qty-$1 WHERE warehouse_id=$2 AND product_id=$3`, q, wid, p); e != nil {
			return e
		}
	}
	_, e = tx.ExecContext(ctx, `UPDATE reservations SET status=$1 WHERE id=$2::uuid`, status, id)
	return e
}
func consume(ctx context.Context, tx *sql.Tx, id string, wid int64) error {
	rows, e := tx.QueryContext(ctx, `SELECT product_id,quantity FROM reservation_items WHERE reservation_id=$1::uuid`, id)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var p, q int64
		if e = rows.Scan(&p, &q); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE stock SET physical_qty=physical_qty-$1,reserved_qty=reserved_qty-$1 WHERE warehouse_id=$2 AND product_id=$3 AND physical_qty>= $1 AND reserved_qty >= $1`, q, wid, p); e != nil {
			return e
		}
	}
	return nil
}
func expireIfNeeded(ctx context.Context, tx *sql.Tx, id string) error {
	var s string
	var wid int64
	var exp time.Time
	if e := tx.QueryRowContext(ctx, `SELECT status,warehouse_id,expires_at FROM reservations WHERE id=$1::uuid FOR UPDATE`, id).Scan(&s, &wid, &exp); e != nil {
		return e
	}
	if s == "pending" && exp.UTC().Before(time.Now().UTC()) {
		return release(ctx, tx, id, wid, "expired")
	}
	return nil
}
func loadReservation(ctx context.Context, tx *sql.Tx, id string, out *Reservation) error {
	if e := tx.QueryRowContext(ctx, `SELECT id::text,warehouse_id,status,created_at,expires_at FROM reservations WHERE id=$1::uuid`, id).Scan(&out.ID, &out.WarehouseID, &out.Status, &out.CreatedAt, &out.ExpiresAt); e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT product_id,quantity FROM reservation_items WHERE reservation_id=$1::uuid ORDER BY product_id`, id)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var i Item
		if e = rows.Scan(&i.ProductID, &i.Quantity); e != nil {
			return e
		}
		out.Items = append(out.Items, i)
	}
	return rows.Err()
}
func withTx(ctx context.Context, db *sql.DB, fn func(context.Context, *sql.Tx) error) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = fn(ctx, tx); e != nil {
		return e
	}
	return tx.Commit()
}
func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%s-%s-%s-%s-%s", hex.EncodeToString(b[:4]), hex.EncodeToString(b[4:6]), hex.EncodeToString(b[6:8]), hex.EncodeToString(b[8:10]), hex.EncodeToString(b[10:])), nil
}
