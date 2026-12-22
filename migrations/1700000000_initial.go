package migrations

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
	"github.com/pocketbase/pocketbase/tools/types"
)

func init() {
	migrations.Register(upInitial, downInitial, "1700000000_initial.go")
}

func upInitial(txApp core.App) error {
	users, err := txApp.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	owner := "id = @request.auth.id"
	users.ListRule = &owner
	users.ViewRule = &owner
	users.CreateRule = nil
	users.UpdateRule = &owner
	users.DeleteRule = nil
	users.ManageRule = nil
	users.Fields.RemoveByName("avatar")
	users.OAuth2.MappedFields.AvatarURL = ""
	users.AuthToken.Duration = 86400
	if err := txApp.Save(users); err != nil {
		return err
	}

	products := sharedCollection("products")
	products.ListRule = types.Pointer("@request.auth.id != '' && enabled = true && (owner = '' || owner = @request.auth.id)")
	products.ViewRule = types.Pointer("@request.auth.id != '' && enabled = true && (owner = '' || owner = @request.auth.id)")
	addFields(products,
		text("name", 120, true), text("slug", 140, true), text("vendor", 120, false),
		text("description", 5000, false), text("homepage", 2000, false),
		text("repository_owner", 100, false), text("repository_name", 100, false),
		json("package_names", 65536), text("debian_source_package", 255, false),
		text("cpe", 1000, false), text("purl", 1000, false),
		json("vulnerability_matching", 65536), boolean("enabled"), relation("owner", users.Id, false, false),
		json("metadata", 65536), selection("ecosystem", true, "semver", "debian"),
	)
	products.AddIndex("idx_products_slug", true, "slug", "")
	products.AddIndex("idx_products_owner_enabled", false, "owner,enabled", "")
	if err := saveCollection(txApp, products); err != nil {
		return err
	}

	subscriptions := ownerCollection("subscriptions")
	addFields(subscriptions,
		relation("user", users.Id, true, true), relation("product", products.Id, true, true),
		boolean("enabled"), boolean("include_prereleases"), boolean("release_notifications"),
		boolean("security_notifications"), boolean("mistral_analysis"),
	)
	subscriptions.AddIndex("idx_subscriptions_user_product", true, "user,product", "")
	subscriptions.AddIndex("idx_subscriptions_user_enabled", false, "user,enabled", "")
	if err := saveCollection(txApp, subscriptions); err != nil {
		return err
	}

	releases := sharedCollection("releases")
	addFields(releases,
		relation("product", products.Id, true, true), text("source", 30, true), text("source_id", 255, true),
		text("tag", 255, true), text("normalized_version", 255, true), text("title", 500, false),
		text("notes", 100000, false), date("published", true), boolean("prerelease"), boolean("draft"),
		text("url", 2000, false), text("payload_hash", 64, true),
	)
	releases.AddIndex("idx_releases_source_dedupe", true, "product,source,source_id", "")
	releases.AddIndex("idx_releases_product_version", false, "product,normalized_version", "")
	if err := saveCollection(txApp, releases); err != nil {
		return err
	}

	vulnerabilities := sharedCollection("vulnerabilities")
	addFields(vulnerabilities,
		text("cve_id", 30, true), text("summary", 20000, false), date("published", true), date("modified", true),
		text("cvss_version", 20, false), text("cvss_vector", 500, false), number("cvss_score", 0, 10),
		selection("severity", true, "unknown", "low", "medium", "high", "critical"),
		json("references", 262144), json("configurations", 1048576), text("source", 30, true),
		text("source_url", 2000, false), json("source_payload", 2097152),
	)
	vulnerabilities.Fields.GetByName("cve_id").(*core.TextField).Pattern = `^CVE-[0-9]{4}-[0-9]{4,}$`
	vulnerabilities.AddIndex("idx_vulnerabilities_source_dedupe", true, "cve_id,source", "")
	vulnerabilities.AddIndex("idx_vulnerabilities_severity", false, "severity,published", "")
	if err := saveCollection(txApp, vulnerabilities); err != nil {
		return err
	}

	productVulnerabilities := sharedCollection("product_vulnerabilities")
	addFields(productVulnerabilities,
		relation("product", products.Id, true, true), relation("vulnerability", vulnerabilities.Id, true, true),
		text("affected_range", 1000, false), text("fixed_version", 255, false),
		selection("matching_confidence", true, "low", "medium", "high"),
		text("source_reference", 2000, false), json("metadata", 65536),
	)
	productVulnerabilities.AddIndex("idx_product_vulnerabilities_lookup", true, "product,vulnerability,affected_range,fixed_version", "")
	productVulnerabilities.AddIndex("idx_product_vulnerabilities_confidence", false, "product,matching_confidence", "")
	if err := saveCollection(txApp, productVulnerabilities); err != nil {
		return err
	}

	updates := sharedCollection("updates")
	addFields(updates,
		relation("product", products.Id, true, true), relation("related_release", releases.Id, false, true),
		text("title", 500, true), text("previous_version", 255, false), text("target_version", 255, false),
		selection("kind", true, "release", "security", "review"),
		selection("severity", true, "unknown", "low", "medium", "high", "critical"),
		text("dedupe_key", 1000, true), date("first_seen", true), date("last_seen", true), json("evidence", 262144),
	)
	updates.AddIndex("idx_updates_dedupe", true, "dedupe_key", "")
	updates.AddIndex("idx_updates_product_queue", false, "product,last_seen", "")
	updates.AddIndex("idx_updates_triage", false, "severity,kind,last_seen", "")
	if err := saveCollection(txApp, updates); err != nil {
		return err
	}

	debianFindings := sharedCollection("debian_findings")
	addFields(debianFindings,
		relation("product", products.Id, true, true), relation("update", updates.Id, false, true),
		text("finding_id", 100, true), text("cve_id", 30, false), text("dsa_id", 100, false),
		text("description", 20000, false), text("release_name", 100, true), text("status", 100, true),
		text("urgency", 100, false), json("repositories", 65536), text("fixed_version", 255, false),
		boolean("fixed_version_zero"), text("tracker_url", 2000, true), text("source_url", 2000, true),
		date("source_time", true), text("payload_hash", 64, true),
	)
	debianFindings.AddIndex("idx_debian_findings_dedupe", true, "product,finding_id,release_name", "")
	debianFindings.AddIndex("idx_debian_findings_update", false, "update,source_time", "")
	if err := saveCollection(txApp, debianFindings); err != nil {
		return err
	}

	updateVulnerabilities := sharedCollection("update_vulnerabilities")
	addFields(updateVulnerabilities,
		relation("update", updates.Id, true, true), relation("vulnerability", vulnerabilities.Id, true, true),
		selection("confidence", true, "low", "medium", "high"), text("source_reference", 2000, false),
	)
	updateVulnerabilities.AddIndex("idx_update_vulnerabilities_pair", true, "update,vulnerability", "")
	if err := saveCollection(txApp, updateVulnerabilities); err != nil {
		return err
	}

	updateStates := ownerCollection("update_states")
	addFields(updateStates,
		relation("user", users.Id, true, true), relation("update", updates.Id, true, true),
		selection("status", true, "to_check", "in_progress", "done", "wont_do"),
		text("note", 2000, false), date("updated_time", true),
	)
	updateStates.AddIndex("idx_update_states_user_update", true, "user,update", "")
	updateStates.AddIndex("idx_update_states_queue", false, "user,status,updated_time", "")
	if err := saveCollection(txApp, updateStates); err != nil {
		return err
	}

	statusHistory := ownerCollection("status_history")
	addFields(statusHistory,
		relation("user", users.Id, true, true), relation("update", updates.Id, true, true),
		selection("previous_status", false, "to_check", "in_progress", "done", "wont_do"),
		selection("new_status", true, "to_check", "in_progress", "done", "wont_do"),
		text("note", 2000, false), date("timestamp", true),
	)
	statusHistory.AddIndex("idx_status_history_update", false, "user,update,timestamp", "")
	if err := saveCollection(txApp, statusHistory); err != nil {
		return err
	}

	hosts := ownerCollection("hosts")
	addFields(hosts,
		relation("user", users.Id, true, true), text("display_name", 255, true), text("hostname", 253, true),
		text("os", 128, false), text("architecture", 64, false), text("script_version", 64, false),
		date("report_generated", true), date("last_import", true), text("source_content_hash", 64, true),
		selection("import_method", true, "manual_file"), text("report_id", 128, false),
	)
	hosts.AddIndex("idx_hosts_user_import", false, "user,last_import", "")
	hosts.AddIndex("idx_hosts_content_hash", false, "user,source_content_hash", "")
	if err := saveCollection(txApp, hosts); err != nil {
		return err
	}

	hostPackages := core.NewBaseCollection("host_packages")
	setReadRule(hostPackages, "host.user = @request.auth.id")
	addFields(hostPackages,
		relation("host", hosts.Id, true, true), text("package_name", 255, true), text("installed_version", 255, true),
		selection("package_manager", true, "dpkg", "rpm", "pacman", "snap", "flatpak"),
		relation("matched_product", products.Id, false, false),
		selection("match_confidence", true, "unmatched", "low", "medium", "high"),
		boolean("affected"), text("fixed_version", 255, false),
		selection("applicability_status", false, "unknown", "affected", "not_affected", "review"), text("applicability_note", 500, false),
	)
	hostPackages.AddIndex("idx_host_packages_inventory", false, "host,package_name", "")
	hostPackages.AddIndex("idx_host_packages_product", false, "matched_product,match_confidence", "")
	if err := saveCollection(txApp, hostPackages); err != nil {
		return err
	}

	imports := ownerCollection("inventory_imports")
	addFields(imports,
		relation("user", users.Id, true, true), relation("host", hosts.Id, false, true),
		text("original_filename", 255, true), text("content_hash", 64, true), text("schema_version", 64, true),
		date("report_generated", true), selection("status", true, "pending", "imported", "rejected"),
		json("match_summary", 65536), text("redacted_error", 500, false), date("confirmation_event", false),
	)
	imports.AddIndex("idx_imports_user_hash", true, "user,content_hash", "")
	imports.AddIndex("idx_imports_history", false, "user,created", "")
	if err := saveCollection(txApp, imports); err != nil {
		return err
	}

	channels := ownerCollection("notification_channels")
	channels.ListRule = nil
	channels.ViewRule = nil
	addFields(channels,
		relation("user", users.Id, true, true), text("name", 120, true), selection("type", true, "ntfy", "gotify"),
		text("server_url", 2000, true), text("destination", 1000, false), boolean("enabled"),
		integer("priority", 0, 10), text("tags", 500, false), boolean("markdown"),
		hiddenText("secret_ref", 128, true), hiddenText("secret_ciphertext", 8192, true), boolean("secret_configured"), json("event_policies", 16384),
	)
	channels.AddIndex("idx_channels_user_enabled", false, "user,enabled", "")
	if err := saveCollection(txApp, channels); err != nil {
		return err
	}

	deliveries := core.NewBaseCollection("notification_deliveries")
	setReadRule(deliveries, "channel.user = @request.auth.id")
	addFields(deliveries,
		relation("channel", channels.Id, true, true), relation("update", updates.Id, false, true),
		text("event_type", 50, true), selection("status", true, "pending", "delivered", "failed", "retrying"),
		integer("response_code", 0, 999), text("redacted_error", 500, false), date("timestamp", true),
	)
	deliveries.AddIndex("idx_deliveries_channel_time", false, "channel,timestamp", "")
	deliveries.AddIndex("idx_deliveries_update", false, "update,timestamp", "")
	if err := saveCollection(txApp, deliveries); err != nil {
		return err
	}

	assessments := sharedCollection("ai_assessments")
	addFields(assessments,
		relation("update", updates.Id, true, true), text("model", 120, true), text("prompt_version", 120, true),
		text("input_hash", 64, true), selection("urgency", true, "low", "medium", "high", "critical"),
		selection("confidence", true, "low", "medium", "high"), text("rationale", 2000, true),
		text("recommended_action", 1000, true), json("evidence_refs", 65536), date("timestamp", true),
	)
	assessments.AddIndex("idx_assessments_cache", true, "update,model,prompt_version,input_hash", "")
	if err := saveCollection(txApp, assessments); err != nil {
		return err
	}

	sourceStates := sharedCollection("source_states")
	addFields(sourceStates,
		text("source", 50, true), text("product_scope", 255, false), date("last_success", false),
		date("last_attempt", false), date("next_run", false),
		selection("health", true, "pending", "healthy", "running", "stale", "failed", "disabled", "not_configured"),
		text("redacted_error", 500, false), json("metadata", 65536),
	)
	sourceStates.AddIndex("idx_source_states_polling", true, "source,product_scope", "")
	sourceStates.AddIndex("idx_source_states_next_run", false, "health,next_run", "")
	return saveCollection(txApp, sourceStates)
}

func downInitial(txApp core.App) error {
	names := []string{
		"source_states", "ai_assessments", "notification_deliveries", "notification_channels",
		"inventory_imports", "host_packages", "hosts", "status_history", "update_states",
		"update_vulnerabilities", "debian_findings", "updates", "product_vulnerabilities", "vulnerabilities",
		"releases", "subscriptions", "products",
	}
	for _, name := range names {
		collection, err := txApp.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err := txApp.Delete(collection); err != nil {
			return err
		}
	}
	return nil
}

func sharedCollection(name string) *core.Collection {
	collection := core.NewBaseCollection(name)
	setReadRule(collection, "@request.auth.id != ''")
	return collection
}

func ownerCollection(name string) *core.Collection {
	collection := core.NewBaseCollection(name)
	setReadRule(collection, "user = @request.auth.id")
	return collection
}

func setReadRule(collection *core.Collection, rule string) {
	collection.ListRule = types.Pointer(rule)
	collection.ViewRule = types.Pointer(rule)
}

func saveCollection(txApp core.App, collection *core.Collection) error {
	collection.Fields.Add(
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	return txApp.Save(collection)
}

func addFields(collection *core.Collection, fields ...core.Field) {
	collection.Fields.Add(fields...)
}

func text(name string, maximum int, required bool) core.Field {
	return &core.TextField{Name: name, Max: maximum, Required: required}
}

func hiddenText(name string, maximum int, required bool) core.Field {
	return &core.TextField{Name: name, Max: maximum, Required: required, Hidden: true}
}

func json(name string, maximum int64) core.Field {
	return &core.JSONField{Name: name, MaxSize: maximum}
}

func boolean(name string) core.Field {
	return &core.BoolField{Name: name}
}

func date(name string, required bool) core.Field {
	return &core.DateField{Name: name, Required: required}
}

func number(name string, minimum, maximum float64) core.Field {
	return &core.NumberField{Name: name, Min: types.Pointer(minimum), Max: types.Pointer(maximum)}
}

func integer(name string, minimum, maximum float64) core.Field {
	return &core.NumberField{Name: name, Min: types.Pointer(minimum), Max: types.Pointer(maximum), OnlyInt: true}
}

func selection(name string, required bool, values ...string) core.Field {
	return &core.SelectField{Name: name, Required: required, Values: values, MaxSelect: 1}
}

func relation(name, collectionID string, required, cascade bool) core.Field {
	return &core.RelationField{Name: name, CollectionId: collectionID, Required: required, CascadeDelete: cascade, MaxSelect: 1}
}
