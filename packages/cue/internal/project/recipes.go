package project

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	RecipePrefix        = "@project/"
	RecipeLibraryPrefix = RecipePrefix + "lib/"
	ModulePrefix        = "project:lib/"
	BuiltinRecipePrefix = "@builtin/"
)

var (
	ErrRecipeRef      = errors.New("invalid recipe or library reference")
	ErrRecipeMissing  = errors.New("recipe or library is not registered")
	ErrRecipeHeader   = errors.New("invalid recipe header")
	ErrRecipeArgument = errors.New("invalid recipe argument")
	ErrRecipeSize     = errors.New("script asset exceeds the byte limit")
)

const recipeSchema = `
CREATE TABLE IF NOT EXISTS script_programs (
	ref TEXT PRIMARY KEY,
	revision TEXT NOT NULL,
	description TEXT NOT NULL,
	digest TEXT NOT NULL,
	body BLOB NOT NULL
) STRICT;`

func recipeProblem(kind error, subject, detail string) error {
	return sceneProblem(kind, subject, detail)
}

type RecipeSummary struct {
	Ref         string `json:"ref"`
	Description string `json:"description"`
}

type scriptProgram struct {
	RecipeSummary
	Digest string `json:"digest"`
	Text   string `json:"text"`
}

func RecipeDigest(source string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(source))) }

func ModuleRef(module string) (string, error) {
	name, prefixed := strings.CutPrefix(module, ModulePrefix)
	name, suffixed := strings.CutSuffix(name, ".star")
	if !prefixed || !suffixed || !catalogID.MatchString(name) {
		return "", recipeProblem(ErrRecipeRef, module, "this library was not supplied; load requires project:lib/NAME.star")
	}
	return RecipeLibraryPrefix + name, nil
}

func (v *Inspection) Recipes(add func(RecipeSummary) error) error {
	rows, err := v.tx.Query(`SELECT ref, description FROM script_programs
		WHERE ref NOT GLOB '@project/lib/*' ORDER BY ref`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var summary RecipeSummary
		if err := rows.Scan(&summary.Ref, &summary.Description); err != nil {
			return err
		}
		if err := add(summary); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (v *Inspection) ReadProgram(ref string, maxBytes int64) (text, digest string, err error) {
	var size int64
	var body []byte
	err = v.tx.QueryRow(`SELECT length(body), CASE WHEN length(body) <= ? THEN body END, digest
		FROM script_programs WHERE ref = ?`, maxBytes, ref).Scan(&size, &body, &digest)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", "", recipeProblem(ErrRecipeMissing, ref, "commit the asset before using its name")
	case err != nil:
		return "", "", err
	case size > maxBytes:
		return "", "", recipeProblem(ErrRecipeSize, ref, "the source exceeds the remaining byte limit")
	}
	text = string(body)
	if RecipeDigest(text) != digest {
		return "", "", fmt.Errorf("registered source for %q does not match its digest", ref)
	}
	return text, digest, nil
}
