package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	_ "github.com/lib/pq"
)

func main() {
	cfg := config.Load()
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	var uid, aid, pc int
	err = db.QueryRow(`SELECT u.id, g.agency_id FROM users u JOIN group_members gm ON gm.user_id = u.id JOIN "groups" g ON g.id = gm.group_id WHERE u.email = 'dany.holgerson@gmail.com' AND g.is_agency = true AND gm.status = 'active' LIMIT 1`).Scan(&uid, &aid)
	if err != nil {
		log.Fatalf("no agency: %v", err)
	}
	db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credits WHERE user_id=$1 AND agency_id IS NULL`, uid).Scan(&pc)
	fmt.Printf("User %d, agency %d, personal credits %d\n", uid, aid, pc)

	if pc > 0 {
		db.Exec(`UPDATE credits SET agency_id=$1 WHERE user_id=$2 AND agency_id IS NULL`, aid, uid)
		fmt.Printf("Moved %d credits to agency %d\n", pc, aid)
	} else {
		db.Exec(`INSERT INTO credits (user_id, agency_id, credits) VALUES ($1,$2,1000) ON CONFLICT (user_id,agency_id) DO UPDATE SET credits=1000`, uid, aid)
		fmt.Println("Added 1000 agency credits")
	}
	os.Exit(0)
}
