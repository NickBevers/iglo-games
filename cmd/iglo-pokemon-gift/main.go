package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/NickBevers/iglo-games/internal/pokemongift"
)

func main() {
	source := flag.String("save", "", "exported English Pokémon Platinum raw save")
	distribution := flag.String("azure-rom", "", "Azure Flute NDS file from the English and European pack")
	target := flag.String("out", "", "path to a new disposable save copy")
	profile := flag.String("profile", "", "managed game profile with a saves directory")
	name := flag.String("save-name", "", "save filename for profile preview and apply")
	expected := flag.String("apply", "", "original save digest printed by the profile preview")
	flag.Parse()
	message, err := run(*source, *distribution, *target, *profile, *name, *expected)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(message)
}

func run(source, distribution, target, profile, name, expected string) (string, error) {
	if flag.NArg() != 0 || distribution == "" ||
		(profile == "" && (source == "" || target == "" || name != "" || expected != "")) ||
		(profile != "" && (source != "" || target != "" || name == "")) {
		return "", fmt.Errorf("supply -azure-rom and either -save with -out or -profile with -save-name")
	}
	rom, err := readExact(distribution, pokemongift.AzureROMSize)
	if err != nil {
		return "", fmt.Errorf("read distribution: %w", err)
	}
	patch := func(save []byte) ([]byte, error) { return pokemongift.ApplyAzureFlute(save, rom) }
	if profile != "" {
		return editProfile(profile, name, expected, patch)
	}
	if err := apply(source, target, patch); err != nil {
		return "", err
	}
	return "Created a save copy with the Azure Flute ready for Mystery Gift pickup.", nil
}

func apply(source, target string, patch giftPatch) error {
	save, err := readExact(source, pokemongift.SaveSize)
	if err != nil {
		return fmt.Errorf("read source save: %w", err)
	}
	updated, err := patch(save)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".iglo-gift-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(updated)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	closeErr := temp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	// Publishing by link fails if another writer already created the target.
	return os.Link(temp.Name(), target)
}

func readExact(path string, size int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(size) {
		return nil, fmt.Errorf("expected a regular file of %d bytes", size)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(size)+1))
	if err != nil {
		return nil, err
	}
	if len(data) != size {
		return nil, fmt.Errorf("file size changed during read")
	}
	return data, nil
}
