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
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		fmt.Println("DB error:", err)
		os.Exit(1)
	}
	defer db.Close()

	// Check credits
	var uid, aid, ac int
	db.QueryRow(`SELECT id FROM users WHERE email='dany.holgerson@gmail.com'`).Scan(&uid)
	db.QueryRow(`SELECT g.agency_id FROM group_members gm JOIN "groups" g ON g.id=gm.group_id WHERE gm.user_id=$1 AND g.is_agency=true AND (gm.status IS NULL OR gm.status='active' OR gm.status='approved') LIMIT 1`, uid).Scan(&aid)
	db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credits WHERE user_id=$1 AND agency_id=$2`, uid, aid).Scan(&ac)
	fmt.Printf("User %d, agency %d, agency_credits %d\n", uid, aid, ac)
	os.Exit(0)
}
