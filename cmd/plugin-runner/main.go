package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"husky/internal/plugintransport"
)

func main() {
	var c plugintransport.Client
	flag.StringVar(&c.WorkerURL, "worker", "", "worker HTTPS origin without trailing slash")
	flag.StringVar(&c.TLS.CertFile, "cert", "", "runner certificate PEM")
	flag.StringVar(&c.TLS.KeyFile, "key", "", "runner private key PEM")
	flag.StringVar(&c.TLS.CAFile, "ca", "", "worker CA PEM")
	flag.StringVar(&c.Claim.PoolID, "pool", "", "approved pool ID")
	flag.IntVar(&c.Claim.Capacity, "capacity", 1, "parallel steps (1-32)")
	flag.StringVar(&c.BaseDir, "base-dir", "", "existing private absolute directory on the local Docker host")
	hosts := flag.String("registries", "", "comma-separated approved registry hosts with optional ports")
	flag.Parse()
	if runtime.GOOS != "linux" {
		log.Fatal("requires a local Linux Docker host with tmpfs mount privileges")
	}
	info, err := os.Lstat(c.BaseDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || !filepath.IsAbs(c.BaseDir) {
		log.Fatal("invalid private base directory")
	}
	c.Claim.Platform = runtime.GOOS + "/" + runtime.GOARCH
	if *hosts != "" {
		c.RegistryHosts = strings.Split(*hosts, ",")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	base, err := filepath.EvalSymlinks(c.BaseDir)
	if err != nil || strings.ContainsAny(base, " ,\t\n\\") {
		log.Fatal("unsupported runner path")
	}
	lock, err := recoverRunner(ctx, base)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	if err := c.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
