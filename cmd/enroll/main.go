package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"semantic-context/enroll"
)

func main() {
	configPath := flag.String("config", "enroll.yaml", "path to enrollment YAML config")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: %s [-config enroll.yaml] [config]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	path := *configPath
	if flag.NArg() > 0 {
		if flag.NArg() > 1 {
			fmt.Fprintln(os.Stderr, "enroll: expected at most one config path")
			os.Exit(2)
		}
		path = flag.Arg(0)
	}

	cfg, err := enroll.LoadConfig(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := enroll.Run(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if result.Reused {
		fmt.Printf("already enrolled: %s\n", result.CertName.String())
		return
	}
	fmt.Printf("enrolled: %s\n", result.CertName.String())
}
