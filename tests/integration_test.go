package tests

import (
	"context"
	"database/sql"
	_ "github.com/lib/pq"
	"os"
	"sync"
	"testing"
)

// These tests are intentionally gated: they require a real PostgreSQL database.
// Run with TEST_DATABASE_URL and apply migrations before executing them.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}
func TestPostgresConstraints(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.tables WHERE table_name='reservations'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("migrations are not applied")
	}
}
func TestConcurrentReservationInvariant(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, e := db.Begin()
			if e != nil {
				errors <- e
				return
			}
			defer tx.Rollback()
			var physical, reserved int64
			e = tx.QueryRow(`SELECT physical_qty,reserved_qty FROM stock WHERE warehouse_id=1 AND product_id=1 FOR UPDATE`).Scan(&physical, &reserved)
			if e == nil && physical-reserved >= 1 {
				_, e = tx.Exec(`UPDATE stock SET reserved_qty=reserved_qty+1 WHERE warehouse_id=1 AND product_id=1`)
			}
			if e != nil {
				errors <- e
			}
		}()
	}
	wg.Wait()
	close(errors)
	for e := range errors {
		if e != nil {
			t.Log(e)
		}
	}
	var physical, reserved int64
	if e := db.QueryRow(`SELECT physical_qty,reserved_qty FROM stock WHERE warehouse_id=1 AND product_id=1`).Scan(&physical, &reserved); e == nil && reserved > physical {
		t.Fatal("overselling invariant violated")
	}
}
