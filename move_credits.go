package fixcredits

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

	var userID int
	var agencyID int
	err = db.QueryRow(`SELECT u.id, g.agency_id FROM users u JOIN group_members gm ON gm.user_id = u.id JOIN "groups" g ON g.id = gm.group_id WHERE u.email = 'dany.holgerson@gmail.com' AND g.is_agency = true AND gm.status = 'active' LIMIT 1`).Scan(&userID, &agencyID)
	if err != nil {
		log.Fatalf("find agency: %v", err)
	}

	var personalCredits int
	db.QueryRow(`SELECT COALESCE(SUM(credits), 0) FROM credits WHERE user_id = $1 AND agency_id IS NULL`, userID).Scan(&personalCredits)
	fmt.Printf("User %d has %d personal credits, agency %d\n", userID, personalCredits, agencyID)

	if personalCredits > 0 {
		_, err = db.Exec(`UPDATE credits SET agency_id = $1 WHERE user_id = $2 AND agency_id IS NULL`, agencyID, userID)
		if err != nil {
			log.Fatalf("move credits: %v", err)
		}
		fmt.Printf("Moved %d credits from personal to agency %d\n", personalCredits, agencyID)
	} else {
		_, err = db.Exec(`INSERT INTO credits (user_id, agency_id, credits) VALUES ($1, $2, 1000) ON CONFLICT (user_id, agency_id) DO UPDATE SET credits = credits.credits + 1000`, userID, agencyID)
		if err != nil {
			log.Fatalf("add credits: %v", err)
		}
		fmt.Println("Added 1000 credits to agency pool")
	}

	os.Exit(0)
}
