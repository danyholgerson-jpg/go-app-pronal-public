package handlers

import "time"

// imageShardPath returns the YYYY/MM shard prefix for image storage.
// New uploads go into monthly sharded directories to avoid Ext4 degradation
// from too many files in a single directory.
// Example: "2026/06/"
func imageShardPath() string {
	return time.Now().Format("2006/01") + "/"
}
