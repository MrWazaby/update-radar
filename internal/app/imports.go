package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/inventory"
	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type importFlowError struct {
	status  int
	message string
}

func (e *importFlowError) Error() string { return e.message }

func (s *Server) handleHosts(e *core.RequestEvent) error {
	hosts, err := s.App.FindRecordsByFilter("hosts", "user = {:user}", "-last_import", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	hostDTOs := make([]map[string]any, 0, len(hosts))
	for _, host := range hosts {
		hostDTOs = append(hostDTOs, s.hostDTO(host))
	}
	imports, err := s.App.FindRecordsByFilter("inventory_imports", "user = {:user}", "-created", 100, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	importDTOs := make([]map[string]any, 0, len(imports))
	for _, item := range imports {
		importDTOs = append(importDTOs, importDTO(item))
	}
	return e.JSON(http.StatusOK, map[string]any{"hosts": hostDTOs, "imports": importDTOs, "external_url": s.Config.ExternalURL})
}

func (s *Server) hostDTO(host *core.Record) map[string]any {
	packages, err := s.App.FindRecordsByFilter("host_packages", "host = {:host}", "", 5000, 0, dbx.Params{"host": host.Id})
	matched, unmatched, affected := 0, 0, 0
	if err == nil {
		for _, item := range packages {
			if item.GetString("matched_product") == "" {
				unmatched++
			} else {
				matched++
			}
			if item.GetBool("affected") {
				affected++
			}
		}
	}
	return map[string]any{
		"id": host.Id, "display_name": host.GetString("display_name"), "hostname": host.GetString("hostname"),
		"os": host.GetString("os"), "architecture": host.GetString("architecture"), "script_version": host.GetString("script_version"),
		"report_generated": formatDate(host, "report_generated"), "last_import": formatDate(host, "last_import"),
		"source_content_hash": host.GetString("source_content_hash"), "import_method": host.GetString("import_method"),
		"report_id": host.GetString("report_id"), "package_count": len(packages), "matched_count": matched,
		"unmatched_count": unmatched, "affected_count": affected, "manual_import": true,
	}
}

func importDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "host_id": record.GetString("host"), "importing_user": record.GetString("user"),
		"original_filename": record.GetString("original_filename"), "content_hash": record.GetString("content_hash"),
		"schema_version": record.GetString("schema_version"), "report_generated": formatDate(record, "report_generated"),
		"status": record.GetString("status"), "match_summary": exportedField(record, "match_summary"),
		"redacted_error": record.GetString("redacted_error"), "confirmation_event": formatDate(record, "confirmation_event"),
		"created": formatDate(record, "created"),
	}
}

func (s *Server) handleImportPreview(e *core.RequestEvent) error {
	file, filename, err := readInventoryUpload(e)
	if err != nil {
		return err
	}
	defer file.Close()
	if e.Request.MultipartForm != nil {
		defer e.Request.MultipartForm.RemoveAll()
	}
	report, err := inventory.Parse(file)
	if err != nil {
		return importValidationHTTPError(e, err)
	}
	report.OriginalName = filename
	products, err := s.App.FindRecordsByFilter("products", "enabled = true && (owner = '' || owner = {:user})", "name", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	productInputs := make([]inventory.Product, 0, len(products))
	productByID := map[string]*core.Record{}
	for _, product := range products {
		productInputs = append(productInputs, inventoryProduct(product))
		productByID[product.Id] = product
	}
	matches := inventory.MatchPackages(report, productInputs)
	duplicate, existingID, err := s.importDuplicate(e.Auth.Id, report.ContentHash)
	if err != nil {
		return s.internalError(e, err)
	}
	hosts, err := s.App.FindRecordsByFilter("hosts", "user = {:user}", "display_name", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	hostOptions := make([]map[string]any, 0, len(hosts))
	for _, host := range hosts {
		hostOptions = append(hostOptions, map[string]any{"id": host.Id, "display_name": host.GetString("display_name"), "hostname": host.GetString("hostname"), "last_import": formatDate(host, "last_import")})
	}
	response := importPreviewDTO(report, filename, matches, productByID, duplicate, existingID, hostOptions)
	response["preview_token"] = s.issueImportPreviewToken(e.Auth.Id, report.ContentHash, time.Now().UTC())
	return e.JSON(http.StatusOK, response)
}

func importPreviewDTO(report *inventory.Report, filename string, matches []inventory.Match, products map[string]*core.Record, duplicate bool, existingID string, hosts []map[string]any) map[string]any {
	matchDTOs := make([]map[string]any, 0, len(matches))
	for _, match := range matches {
		productName := match.ProductName
		if product := products[match.ProductID]; product != nil {
			productName = product.GetString("name")
		}
		matchDTOs = append(matchDTOs, map[string]any{
			"package": match.Package, "product_id": match.ProductID, "product_name": productName,
			"confidence": match.Confidence, "subscribable": match.Confidence == "high",
			"selected": match.Confidence == "high" && !duplicate,
		})
	}
	return map[string]any{
		"filename": filename, "content_hash": report.ContentHash, "schema_version": report.SchemaVersion,
		"report_id": report.ReportID, "generated_at": report.GeneratedAt, "hostname": report.Hostname,
		"os": report.OS, "architecture": report.Architecture, "script_version": report.ScriptVersion,
		"package_count": len(report.Packages), "matches": matchDTOs, "match_summary": inventory.Summarize(matches),
		"duplicate": duplicate, "existing_import_id": existingID, "hosts": hosts,
	}
}

func (s *Server) handleImportConfirm(e *core.RequestEvent) error {
	file, filename, err := readInventoryUpload(e)
	if err != nil {
		return err
	}
	defer file.Close()
	if e.Request.MultipartForm != nil {
		defer e.Request.MultipartForm.RemoveAll()
	}
	report, err := inventory.Parse(file)
	if err != nil {
		return importValidationHTTPError(e, err)
	}
	if e.Request.FormValue("confirmed") != "true" || e.Request.FormValue("preview_hash") != report.ContentHash || !s.validImportPreviewToken(e.Request.FormValue("preview_token"), e.Auth.Id, report.ContentHash, time.Now().UTC()) {
		return e.BadRequestError("Review the same file and explicitly confirm the import.", nil)
	}
	target := e.Request.FormValue("target")
	if target != "new" && target != "replace" {
		return e.BadRequestError("Choose a new snapshot or an owned snapshot to replace.", nil)
	}
	var selected []string
	if raw := e.Request.FormValue("product_ids"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &selected); err != nil {
			return e.BadRequestError("Selected product IDs are invalid.", nil)
		}
	}
	displayName := strings.TrimSpace(e.Request.FormValue("display_name"))
	if displayName == "" {
		displayName = report.Hostname
	}
	if len(displayName) > 255 {
		return e.BadRequestError("Display name must not exceed 255 characters.", nil)
	}
	products, err := s.App.FindRecordsByFilter("products", "enabled = true && (owner = '' || owner = {:user})", "name", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	productInputs := make([]inventory.Product, 0, len(products))
	for _, product := range products {
		productInputs = append(productInputs, inventoryProduct(product))
	}
	matches := inventory.MatchPackages(report, productInputs)
	highConfidence := map[string]bool{}
	matchedProducts := map[string]bool{}
	for _, match := range matches {
		if match.Confidence == "high" {
			highConfidence[match.ProductID] = true
		}
		if match.ProductID != "" && match.Confidence != "low" {
			matchedProducts[match.ProductID] = true
		}
	}
	for _, productID := range selected {
		if !highConfidence[productID] {
			return e.BadRequestError("Only selected high-confidence package matches can be subscribed.", nil)
		}
	}
	var host *core.Record
	var importRecord *core.Record
	var pending []string
	err = s.App.RunInTransaction(func(txApp core.App) error {
		duplicate, _, err := s.importDuplicateTx(txApp, e.Auth.Id, report.ContentHash)
		if err != nil {
			return err
		}
		if duplicate {
			return &importFlowError{status: http.StatusConflict, message: "This exact file was already imported. No changes were made."}
		}
		if target == "replace" {
			hostID := e.Request.FormValue("host_id")
			host, err = txApp.FindFirstRecordByFilter("hosts", "id = {:id} && user = {:user}", dbx.Params{"id": hostID, "user": e.Auth.Id})
			if errors.Is(err, sql.ErrNoRows) {
				return &importFlowError{status: http.StatusNotFound, message: "The snapshot to replace was not found in your account."}
			}
			if err != nil {
				return err
			}
			oldPackages, err := txApp.FindRecordsByFilter("host_packages", "host = {:host}", "", 0, 0, dbx.Params{"host": host.Id})
			if err != nil {
				return err
			}
			for _, item := range oldPackages {
				if err := txApp.Delete(item); err != nil {
					return err
				}
			}
		} else {
			host = core.NewRecord(mustCollection(txApp, "hosts"))
			host.Set("user", e.Auth.Id)
			host.Set("import_method", "manual_file")
		}
		host.Set("display_name", displayName)
		host.Set("hostname", report.Hostname)
		host.Set("os", report.OS)
		host.Set("architecture", report.Architecture)
		host.Set("script_version", report.ScriptVersion)
		host.Set("report_generated", mustDateTime(report.GeneratedTime))
		host.Set("last_import", mustDateTime(time.Now().UTC()))
		host.Set("source_content_hash", report.ContentHash)
		host.Set("report_id", report.ReportID)
		if err := txApp.Save(host); err != nil {
			return err
		}
		for _, match := range matches {
			item := core.NewRecord(mustCollection(txApp, "host_packages"))
			item.Set("host", host.Id)
			item.Set("package_name", match.Package.Name)
			item.Set("installed_version", match.Package.Version)
			item.Set("package_manager", match.Package.Manager)
			item.Set("matched_product", match.ProductID)
			item.Set("match_confidence", match.Confidence)
			item.Set("affected", false)
			item.Set("applicability_status", "unknown")
			item.Set("applicability_note", "Applicability has not been recomputed for this snapshot.")
			if err := txApp.Save(item); err != nil {
				return err
			}
		}
		for _, productID := range selected {
			if _, err := accessibleProduct(txApp, productID, e.Auth.Id); err != nil {
				return &importFlowError{status: http.StatusBadRequest, message: "A selected product is not available to your account."}
			}
			if _, err := ensureSubscription(txApp, e.Auth.Id, productID); err != nil {
				return err
			}
			if err := s.backfillReleases(txApp, e.Auth.Id, productID); err != nil {
				return err
			}
		}
		for productID := range matchedProducts {
			ids, err := s.recomputeApplicabilityTx(txApp, productID)
			if err != nil {
				return err
			}
			pending = append(pending, ids...)
		}
		importRecord = core.NewRecord(mustCollection(txApp, "inventory_imports"))
		importRecord.Set("user", e.Auth.Id)
		importRecord.Set("host", host.Id)
		importRecord.Set("original_filename", filename)
		importRecord.Set("content_hash", report.ContentHash)
		importRecord.Set("schema_version", report.SchemaVersion)
		importRecord.Set("report_generated", mustDateTime(report.GeneratedTime))
		importRecord.Set("status", "imported")
		importRecord.Set("match_summary", inventory.Summarize(matches))
		importRecord.Set("redacted_error", "")
		importRecord.Set("confirmation_event", mustDateTime(time.Now().UTC()))
		return txApp.Save(importRecord)
	})
	var flow *importFlowError
	if errors.As(err, &flow) {
		return e.Error(flow.status, flow.message, nil)
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return e.Error(http.StatusConflict, "This exact file was already imported. No changes were made.", nil)
		}
		s.recordRejectedImport(e.Auth.Id, report, filename, inventory.Summarize(matches), err)
		return s.internalError(e, err)
	}
	s.notifyPending(pending)
	status := http.StatusCreated
	if target == "replace" {
		status = http.StatusOK
	}
	return e.JSON(status, map[string]any{"host": s.hostDTO(host), "import": importDTO(importRecord), "manual_import": true})
}

func readInventoryUpload(e *core.RequestEvent) (io.ReadCloser, string, error) {
	e.Request.Body = http.MaxBytesReader(e.Response, e.Request.Body, inventory.MaxFileSize+(1<<20))
	if err := e.Request.ParseMultipartForm(inventory.MaxFileSize); err != nil {
		return nil, "", e.Error(http.StatusRequestEntityTooLarge, "Choose one JSON file no larger than 2 MiB.", nil)
	}
	file, header, err := e.Request.FormFile("file")
	if err != nil {
		return nil, "", e.BadRequestError("Choose one inventory JSON file.", nil)
	}
	if header.Size > inventory.MaxFileSize {
		file.Close()
		return nil, "", e.Error(http.StatusRequestEntityTooLarge, "The inventory file exceeds the 2 MiB limit.", nil)
	}
	filename := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	if filename == "." || filename == "" || len(filename) > 255 {
		file.Close()
		return nil, "", e.BadRequestError("The inventory filename is invalid.", nil)
	}
	return file, filename, nil
}

func importValidationHTTPError(e *core.RequestEvent, err error) error {
	status := http.StatusBadRequest
	if strings.Contains(err.Error(), "2 MiB") {
		status = http.StatusRequestEntityTooLarge
	}
	return e.Error(status, "Inventory validation failed: "+notify.SafeError(err.Error()), nil)
}

func (s *Server) importDuplicate(userID, hash string) (bool, string, error) {
	return s.importDuplicateTx(s.App, userID, hash)
}

func (s *Server) importDuplicateTx(txApp core.App, userID, hash string) (bool, string, error) {
	record, err := txApp.FindFirstRecordByFilter("inventory_imports", "user = {:user} && content_hash = {:hash}", dbx.Params{"user": userID, "hash": hash})
	if err == nil {
		return true, record.Id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, "", err
	}
	host, err := txApp.FindFirstRecordByFilter("hosts", "user = {:user} && source_content_hash = {:hash}", dbx.Params{"user": userID, "hash": hash})
	if err == nil {
		return true, host.Id, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	return false, "", err
}

func (s *Server) recordRejectedImport(userID string, report *inventory.Report, filename string, summary map[string]int, cause error) {
	duplicate, _, err := s.importDuplicate(userID, report.ContentHash)
	if err != nil || duplicate {
		return
	}
	record := core.NewRecord(mustCollection(s.App, "inventory_imports"))
	record.Set("user", userID)
	record.Set("original_filename", filename)
	record.Set("content_hash", report.ContentHash)
	record.Set("schema_version", report.SchemaVersion)
	record.Set("report_generated", mustDateTime(report.GeneratedTime))
	record.Set("status", "rejected")
	record.Set("match_summary", summary)
	record.Set("redacted_error", notify.SafeError(cause.Error()))
	record.Set("confirmation_event", mustDateTime(time.Now().UTC()))
	_ = s.App.Save(record)
}
