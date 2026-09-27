package main

import (
	"fmt"
	"os"

	"github.com/3rdvn/affiliate-saas/backend/internal/install"
)

func main() {
	opts := install.Options{
		Root:        os.Getenv("HUB_INSTALL_ROOT"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		ListenAddr:  os.Getenv("HTTP_ADDR"),
		ControlURL:  os.Getenv("CONTROL_URL"),
		LicenseID:   os.Getenv("HUB_LICENSE_ID"),
		APIToken:    os.Getenv("HUB_API_TOKEN"),
		Domain:      os.Getenv("HUB_DOMAIN"),
		Version:     os.Getenv("HUB_VERSION"),
		Channel:     os.Getenv("HUB_CHANNEL"),
	}
	if err := install.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "install failed")
		os.Exit(1)
	}
}
