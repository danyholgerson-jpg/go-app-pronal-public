package main

import (
	"fmt"
	"log"

	"github.com/danyholgerson-jpg/pronal-go/internal/config"
	"github.com/danyholgerson-jpg/pronal-go/internal/models"
	"github.com/danyholgerson-jpg/pronal-go/internal/services"
	_ "github.com/lib/pq"
	"database/sql"
)

func main() {
	cfg := config.Load()
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	userModel := models.NewUserModel(db)
	emailSvc := services.NewEmailService(userModel, cfg)

	// Use real image URLs that exist on disk
	thumbs := `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
	thumbs += `<img src="http://danyai.ddns.net:5050/media/img/thumb/2026/06/listing_1_1780945246316111315.jpg" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image 1" />`
	thumbs += `<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">Image 1: pass</span></div>`
	thumbs += `<div style="display:inline-block;margin:6px;vertical-align:top;text-align:center">`
	thumbs += `<img src="http://danyai.ddns.net:5050/media/img/thumb/2026/06/listing_1_1780945246367845540.jpg" width="80" height="80" style="object-fit:cover;border-radius:6px;display:block;border:1px solid #e5e7eb" alt="Image 2" />`
	thumbs += `<span style="font-size:12px;color:#374151;display:block;margin-top:4px;max-width:100px;word-wrap:break-word">Image 2: rejected - not suitable</span></div>`

	err = emailSvc.SendPostStatusUpdate(
		"dany.holgerson@gmail.com",
		"Test Listing Title",
		"Test Listing Title EN",
		"Test Listing Title IT",
		"active",
		"",
		"http://danyai.ddns.net:5050/property/1",
		"Image 1: pass\nImage 2: rejected - not suitable",
		thumbs,
		"http://danyai.ddns.net:5050",
	)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
	} else {
		fmt.Println("Email sent successfully!")
	}
}
