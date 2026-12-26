package dataset

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

var ErrNotImplemented = errors.New("not implemented")

type Bundle struct {
	Wordle      *WordleData
	Krillion    *KrillionData
	WordBomb    *WordBombData
	HigherLower *HigherLowerData
}

func LoadAll(dataDir string, embeddedFS fs.FS) (*Bundle, error) {
	var fsys fs.FS
	if dataDir != "" {
		info, err := os.Stat(dataDir)
		if err != nil {
			return nil, fmt.Errorf("stat data dir %q: %w", dataDir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("data dir %q is not a directory", dataDir)
		}
		fsys = os.DirFS(dataDir)
	} else {
		if embeddedFS == nil {
			return nil, errors.New("embedded dataset filesystem is nil")
		}
		fsys = embeddedFS
	}

	wordle, err := loadWordle(fsys)
	if err != nil {
		return nil, fmt.Errorf("load wordle dataset: %w", err)
	}

	krillion, err := loadKrillion(fsys)
	if err != nil {
		return nil, fmt.Errorf("load krillion dataset: %w", err)
	}

	wordBomb, err := loadWordBomb(fsys)
	if err != nil {
		return nil, fmt.Errorf("load wordbomb dataset: %w", err)
	}

	higherLower, err := loadHigherLower(fsys)
	if err != nil {
		return nil, fmt.Errorf("load higherlower dataset: %w", err)
	}

	return &Bundle{
		Wordle:      wordle,
		Krillion:    krillion,
		WordBomb:    wordBomb,
		HigherLower: higherLower,
	}, nil
}
