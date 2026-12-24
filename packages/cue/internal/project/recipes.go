package project

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

const (
	RecipePrefix        = "@project/"
	RecipeLibraryPrefix = RecipePrefix + "lib/"
	ModulePrefix        = "project:lib/"
	starExtension       = ".star"
)

var (
	ErrRecipeRef      = errors.New("invalid recipe reference")
	ErrRecipeMissing  = errors.New("recipe is not registered")
	ErrRecipeHeader   = errors.New("invalid recipe header")
	ErrRecipeSource   = errors.New("cannot read recipe source")
	ErrRecipeArgument = errors.New("invalid recipe argument")
	ErrRecipeSize     = errors.New("recipe source exceeds the program byte limit")
)

func recipeProblem(kind error, subject, detail string) error {
	return sceneProblem(kind, subject, detail)
}

type RecipeSummary struct {
	Ref         string `json:"ref"`
	Description string `json:"description"`
}

type RecipePin struct {
	Digest       string
	Dependencies map[string]string
}

func RecipeDigest(source []byte) string { return fmt.Sprintf("%x", sha256.Sum256(source)) }

func recipeName(ref string) (string, bool) {
	name, ok := strings.CutPrefix(ref, RecipePrefix)
	return name, ok && catalogID.MatchString(name)
}

func libraryName(ref string) (string, bool) {
	name, ok := strings.CutPrefix(ref, RecipeLibraryPrefix)
	return name, ok && catalogID.MatchString(name)
}

func moduleName(module string) (string, bool) {
	name, prefixed := strings.CutPrefix(module, ModulePrefix)
	name, suffixed := strings.CutSuffix(name, starExtension)
	return name, prefixed && suffixed && catalogID.MatchString(name)
}

func (p *Project) ReadRecipe(ref string, maxBytes int) ([]byte, error) {
	dir, name := "recipes", ""
	var ok bool
	if name, ok = libraryName(ref); ok {
		dir = "lib"
	} else if name, ok = recipeName(ref); !ok {
		return nil, recipeProblem(ErrRecipeRef, ref, "use @project/NAME or @project/lib/NAME")
	}
	return p.readRecipeSource(dir, name, ref, maxBytes)
}

func (p *Project) ReadRecipeModule(module string, maxBytes int) ([]byte, error) {
	name, ok := moduleName(module)
	if !ok {
		return nil, recipeProblem(ErrRecipeRef, module, "load requires project:lib/NAME.star")
	}
	return p.readRecipeSource("lib", name, module, maxBytes)
}

func (p *Project) readRecipeSource(dir, name, subject string, maxBytes int) ([]byte, error) {
	root, err := p.openRecipeDir(dir)
	if err != nil {
		return nil, recipeProblem(ErrRecipeSource, subject, err.Error())
	}
	defer root.Close()
	return readRecipeFile(root, name+starExtension, subject, maxBytes)
}

func (p *Project) openRecipeDir(dir string) (*os.Root, error) {
	root, err := os.OpenRoot(p.RootPath())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s must be a real directory", dir)
	}
	child, err := root.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if opened, err := child.Stat("."); err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, fmt.Errorf("%s changed while opening it", dir)
	}
	return child, nil
}

func readRecipeFile(dir *os.Root, name, subject string, maxBytes int) ([]byte, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, recipeProblem(ErrRecipeSource, subject, err.Error())
	}
	if !info.Mode().IsRegular() {
		return nil, recipeProblem(ErrRecipeSource, subject, "expected a regular .star file")
	}
	if info.Size() > int64(maxBytes) {
		return nil, recipeProblem(ErrRecipeSize, subject, name)
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, recipeProblem(ErrRecipeSource, subject, err.Error())
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, recipeProblem(ErrRecipeSource, subject, "source changed while opening it")
	}
	source, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, recipeProblem(ErrRecipeSource, subject, err.Error())
	}
	if len(source) > maxBytes {
		return nil, recipeProblem(ErrRecipeSize, subject, name)
	}
	return source, nil
}

func (p *Project) Libraries(ctx context.Context, maxBytes int) ([]RecipeSummary, error) {
	libraries := make([]RecipeSummary, 0)
	root, err := p.openRecipeDir("lib")
	if errors.Is(err, fs.ErrNotExist) {
		return libraries, nil
	}
	if err != nil {
		return nil, recipeProblem(ErrRecipeSource, RecipeLibraryPrefix, err.Error())
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, isStar := strings.CutSuffix(entry.Name(), starExtension)
		if !isStar || !catalogID.MatchString(name) || entry.IsDir() {
			continue
		}
		ref := RecipeLibraryPrefix + name
		source, err := readRecipeFile(root, entry.Name(), ref, maxBytes)
		if err != nil {
			return nil, err
		}
		header, err := ParseRecipeHeader(ref, source, true)
		if err != nil {
			return nil, err
		}
		libraries = append(libraries, RecipeSummary{Ref: ref, Description: header.Description})
	}
	return libraries, nil
}

const recipeSchema = `
CREATE TABLE IF NOT EXISTS recipe_sources (
	digest TEXT PRIMARY KEY,
	body BLOB NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS named_recipes (
	ref TEXT PRIMARY KEY,
	description TEXT NOT NULL,
	digest TEXT NOT NULL REFERENCES recipe_sources(digest),
	dependencies TEXT NOT NULL
) STRICT;`

// RegisterRecipe publishes the exact graph from validation in one transaction.
func (p *Project) RegisterRecipe(ctx context.Context, summary RecipeSummary, source []byte, modules map[string][]byte) (Identity, RecipePin, error) {
	if _, ok := recipeName(summary.Ref); !ok {
		return Identity{}, RecipePin{}, recipeProblem(ErrRecipeRef, summary.Ref, "register a recipe at @project/NAME")
	}
	pin := RecipePin{Digest: RecipeDigest(source), Dependencies: make(map[string]string, len(modules))}
	for module, body := range modules {
		pin.Dependencies[module] = RecipeDigest(body)
	}
	dependencies, err := json.Marshal(pin.Dependencies)
	if err != nil {
		return Identity{}, RecipePin{}, err
	}
	tx, err := p.beginCatalogContext(ctx, catalogCreate)
	if err != nil {
		return Identity{}, RecipePin{}, err
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, RecipePin{}, err
	}
	if _, err := tx.ExecContext(ctx, recipeSchema); err != nil {
		return Identity{}, RecipePin{}, err
	}
	// Re-registering exact bytes can also restore a damaged source row.
	const store = `INSERT INTO recipe_sources (digest, body) VALUES (?, ?)
		ON CONFLICT(digest) DO UPDATE SET body = excluded.body WHERE recipe_sources.body <> excluded.body`
	if _, err := tx.ExecContext(ctx, store, pin.Digest, source); err != nil {
		return Identity{}, RecipePin{}, err
	}
	for module, body := range modules {
		if _, err := tx.ExecContext(ctx, store, pin.Dependencies[module], body); err != nil {
			return Identity{}, RecipePin{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO named_recipes (ref, description, digest, dependencies)
		VALUES (?, ?, ?, ?) ON CONFLICT(ref) DO UPDATE SET description = excluded.description,
		digest = excluded.digest, dependencies = excluded.dependencies`, summary.Ref, summary.Description, pin.Digest, string(dependencies)); err != nil {
		return Identity{}, RecipePin{}, err
	}
	return identity, pin, tx.Commit()
}

func (v *Inspection) Recipes() ([]RecipeSummary, error) {
	recipes := make([]RecipeSummary, 0)
	if v.tx == nil || !v.tx.hasRecipes {
		return recipes, nil
	}
	rows, err := v.tx.Query(`SELECT ref, description FROM named_recipes ORDER BY ref`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var summary RecipeSummary
		if err := rows.Scan(&summary.Ref, &summary.Description); err != nil {
			return nil, err
		}
		recipes = append(recipes, summary)
	}
	return recipes, rows.Err()
}

func (v *Inspection) Recipe(ref string) (RecipePin, error) {
	if _, ok := recipeName(ref); !ok {
		return RecipePin{}, recipeProblem(ErrRecipeRef, ref, "run a registered recipe at @project/NAME")
	}
	missing := recipeProblem(ErrRecipeMissing, ref, "register the recipe before using its name")
	if v.tx == nil || !v.tx.hasRecipes {
		return RecipePin{}, missing
	}
	var pin RecipePin
	var dependencies []byte
	err := v.tx.QueryRow(`SELECT digest, dependencies FROM named_recipes WHERE ref = ?`, ref).Scan(&pin.Digest, &dependencies)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipePin{}, missing
	}
	if err != nil {
		return RecipePin{}, err
	}
	if err := json.Unmarshal(dependencies, &pin.Dependencies); err != nil || pin.Dependencies == nil {
		return RecipePin{}, recipeProblem(ErrRecipeSource, ref, "registered dependency map is damaged")
	}
	for module := range pin.Dependencies {
		if _, ok := moduleName(module); !ok {
			return RecipePin{}, recipeProblem(ErrRecipeSource, ref, "registered dependency map contains an invalid library reference")
		}
	}
	return pin, nil
}

func (v *Inspection) RecipeBytes(ref, digest string, maxBytes int) ([]byte, error) {
	var size int
	var source []byte
	err := v.tx.QueryRow(`SELECT length(body), CASE WHEN length(body) <= ? THEN body END
		FROM recipe_sources WHERE digest = ?`, maxBytes, digest).Scan(&size, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, recipeProblem(ErrRecipeSource, ref, "registered source is missing")
	}
	if err != nil {
		return nil, err
	}
	if size > maxBytes {
		return nil, recipeProblem(ErrRecipeSize, ref, "registered source exceeds the remaining program bytes")
	}
	if RecipeDigest(source) != digest {
		return nil, recipeProblem(ErrRecipeSource, ref, "registered source does not match its digest")
	}
	return source, nil
}
