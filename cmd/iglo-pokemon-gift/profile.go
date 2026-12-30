package main

import (
	"github.com/NickBevers/iglo-games/internal/pokemongift"
	"github.com/NickBevers/iglo-games/internal/savefile"
)

type giftPatch func([]byte) ([]byte, error)

func editProfile(profile, name, expected string, patch giftPatch) (string, error) {
	return savefile.EditProfile(profile, name, expected, pokemongift.SaveSize, patch)
}
