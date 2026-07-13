package main

import (
	"cmp"
	"os"

	"google-assistant-v2/internal/handler"
)

func main() {
	handler.Router().Run(":" + cmp.Or(os.Getenv("PORT"), "8080"))
}
