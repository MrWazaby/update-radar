package migrations

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

type catalogProduct struct {
	Name                string
	Slug                string
	Vendor              string
	Description         string
	Homepage            string
	RepositoryOwner     string
	RepositoryName      string
	PackageNames        []string
	DebianSourcePackage string
	CPE                 string
	PURL                string
	Ecosystem           string
}

var catalog = []catalogProduct{
	{"OpenSSL", "openssl", "OpenSSL", "TLS, cryptography, and SSL library tooling.", "https://openssl.org/", "openssl", "openssl", []string{"openssl", "libssl3", "libssl3t64"}, "openssl", "cpe:2.3:a:openssl:openssl:*:*:*:*:*:*:*:*", "pkg:deb/debian/openssl", "debian"},
	{"PostgreSQL", "postgresql", "PostgreSQL Global Development Group", "Object-relational database server and client packages.", "https://www.postgresql.org/", "postgres", "postgres", []string{"postgresql", "postgresql-15", "postgresql-16", "postgresql-17", "postgresql-client"}, "postgresql-15", "cpe:2.3:a:postgresql:postgresql:*:*:*:*:*:*:*:*", "pkg:deb/debian/postgresql-15", "debian"},
	{"Redis", "redis", "Redis", "In-memory data structure store and server packages.", "https://redis.io/", "redis", "redis", []string{"redis", "redis-server", "redis-tools"}, "redis", "cpe:2.3:a:redis:redis:*:*:*:*:*:*:*:*", "pkg:deb/debian/redis", "debian"},
	{"Caddy", "caddy", "Caddy", "Extensible web server with automatic HTTPS.", "https://caddyserver.com/", "caddyserver", "caddy", []string{"caddy"}, "caddy", "cpe:2.3:a:caddyserver:caddy:*:*:*:*:*:*:*:*", "pkg:deb/debian/caddy", "debian"},
	{"curl", "curl", "curl", "Command-line tool and library for transferring data.", "https://curl.se/", "curl", "curl", []string{"curl", "libcurl4", "libcurl4t64"}, "curl", "cpe:2.3:a:curl:curl:*:*:*:*:*:*:*:*", "pkg:deb/debian/curl", "debian"},
	{"Git", "git", "Git", "Distributed version control system.", "https://git-scm.com/", "git", "git", []string{"git", "git-man"}, "git", "cpe:2.3:a:git:git:*:*:*:*:*:*:*:*", "pkg:deb/debian/git", "debian"},
	{"NGINX", "nginx", "NGINX", "Web server, reverse proxy, and load balancer.", "https://nginx.org/", "nginx", "nginx", []string{"nginx", "nginx-core", "nginx-light"}, "nginx", "cpe:2.3:a:nginx:nginx:*:*:*:*:*:*:*:*", "pkg:deb/debian/nginx", "debian"},
	{"Node.js", "nodejs", "OpenJS Foundation", "JavaScript runtime built on Chrome's V8 engine.", "https://nodejs.org/", "nodejs", "node", []string{"nodejs", "nodejs-doc"}, "nodejs", "cpe:2.3:a:nodejs:node.js:*:*:*:*:*:*:*:*", "pkg:deb/debian/nodejs", "debian"},
}

func init() {
	migrations.Register(upCatalog, downCatalog, "1700000001_catalog.go")
}

func upCatalog(txApp core.App) error {
	for _, item := range catalog {
		record := core.NewRecord(mustCollection(txApp, "products"))
		record.Set("name", item.Name)
		record.Set("slug", item.Slug)
		record.Set("vendor", item.Vendor)
		record.Set("description", item.Description)
		record.Set("homepage", item.Homepage)
		record.Set("repository_owner", item.RepositoryOwner)
		record.Set("repository_name", item.RepositoryName)
		record.Set("package_names", item.PackageNames)
		record.Set("debian_source_package", item.DebianSourcePackage)
		record.Set("cpe", item.CPE)
		record.Set("purl", item.PURL)
		record.Set("enabled", true)
		record.Set("ecosystem", item.Ecosystem)
		record.Set("vulnerability_matching", map[string]any{"keyword": item.Name})
		record.Set("metadata", map[string]any{"cve_ids": []string{}})
		if err := txApp.Save(record); err != nil {
			return err
		}
	}
	return nil
}

func downCatalog(txApp core.App) error {
	products := mustCollection(txApp, "products")
	for _, item := range catalog {
		record, err := txApp.FindFirstRecordByData(products, "slug", item.Slug)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(record); err != nil {
			return err
		}
	}
	return nil
}

func mustCollection(txApp core.App, name string) *core.Collection {
	collection, err := txApp.FindCollectionByNameOrId(name)
	if err != nil {
		panic(err)
	}
	return collection
}
