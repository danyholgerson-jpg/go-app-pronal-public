package main

import (
	"database/sql"
	"fmt"
	"os"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	_ "github.com/lib/pq"
)

func main() {
	cfg := config.Load()
	db, _ := sql.Open("postgres", cfg.DatabaseURL)
	defer db.Close()

	var uid, aid int
	var status string
	db.QueryRow(`SELECT id FROM users WHERE email='dany.holgerson@gmail.com'`).Scan(&uid)

	err := db.QueryRow(`SELECT g.agency_id FROM group_members gm JOIN "groups" g ON g.id=gm.group_id WHERE gm.user_id=$1 AND g.is_agency=true AND (gm.status='active') LIMIT 1`, uid).Scan(&aid)
	fmt.Printf("OLD query (status='active'): err=%v, aid=%d\n", err, aid)

	err2 := db.QueryRow(`SELECT g.agency_id FROM group_members gm JOIN "groups" g ON g.id=gm.group_id WHERE gm.user_id=$1 AND g.is_agency=true AND (gm.status IS NULL OR gm.status='active' OR gm.status='approved') LIMIT 1`, uid).Scan(&aid)
	fmt.Printf("NEW query (null/active/approved): err=%v, aid=%d\n", err2, aid)

	db.QueryRow(`SELECT gm.status FROM group_members gm JOIN "groups" g ON g.id=gm.group_id WHERE gm.user_id=$1 AND g.is_agency=true LIMIT 1`, uid).Scan(&status)
	fmt.Printf("User's group_members status: '%s'\n", status)

	var ac int
	db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credits WHERE user_id=$1 AND agency_id IS NULL`, uid).Scan(&ac)
	fmt.Printf("Personal credits: %d\n", ac)

	db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credits WHERE user_id=$1 AND agency_id IS NOT NULL`, uid).Scan(&ac)
	fmt.Printf("Agency credits: %d\n", ac)

	os.Exit(0)
}
