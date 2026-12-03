// teamx-build is a build-time tool in its own module; it is not a TeamX command.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/go-aie/teamx/build/recipe"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	input := flag.String("recipe", "", "versioned recipe JSON file (required)")
	source := flag.String("source", "", "explicit local TeamX Git root; omit to resolve the fixed published module")
	output := flag.String("output-dir", "", "exclusive candidate/evidence directory for a new build")
	isolated := flag.Bool("isolate-resources", false, "derive a controlled compiler source view (automatic for selected/v1 recipes)")
	writeEmbed := flag.Bool("write-default-web-embed", false, "regenerate default Web embed and static platform contributions from SOURCE rules")
	binary := flag.String("verify-binary", "", "verify an existing SDK binary without rebuilding")
	records := flag.String("build-record", "", "SDK record directory for -verify-binary")
	timeout := flag.Duration("timeout", 5*time.Minute, "total native build deadline")
	flag.Parse()
	if *writeEmbed {
		if *source == "" || *input != "" || *output != "" || *binary != "" || *records != "" || *isolated || flag.NArg() != 0 {
			return fmt.Errorf("usage: teamx-build -source ROOT -write-default-web-embed")
		}
		raw, err := recipe.DefaultWebEmbed(*source)
		if err != nil {
			return err
		}
		contributions, err := recipe.DefaultPlatformContributions(*source)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*source, "internal/web/embed.go"), raw, 0644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(*source, "internal/web/assets/platform-contributions.mjs"), contributions, 0644)
	}
	if *input == "" || (*output == "" && *binary == "") || (*binary == "") != (*records == "") || (*output != "" && *binary != "") || flag.NArg() != 0 || *timeout <= 0 {
		return fmt.Errorf("usage: teamx-build -recipe FILE [-source ROOT] (-output-dir DIR [-isolate-resources] | -verify-binary FILE -build-record DIR) [-timeout 5m]")
	}
	file, err := os.Open(*input)
	if err != nil {
		return err
	}
	defer file.Close()
	normalized, err := recipe.Decode(file)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	if *binary != "" {
		if *isolated {
			return fmt.Errorf("-isolate-resources is a build option; verification reads the recorded derivation")
		}
		accepted, err := recipe.Verify(ctx, normalized, *source, *binary, *records)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(accepted)
	}
	build := recipe.Build
	if *isolated {
		build = recipe.BuildIsolated
	}
	result, err := build(ctx, normalized, *source, *output)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
