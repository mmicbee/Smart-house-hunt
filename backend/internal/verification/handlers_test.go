package verification

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"

	"smart-house-hunt/internal/auth"
	"smart-house-hunt/middleware"
)

const testSecret = "verification-test-jwt-secret"

func generateTestToken(userID int64, role string) string {
	tok, _ := auth.GenerateToken(testSecret, userID, role, time.Hour)
	return tok
}

func setupTestRouter(db *sql.DB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())

	// Only property images are static! User documents are NOT!
	router.Static("/uploads/property-images", "storage/property-images")

	repo := NewRepository(db)
	handler := NewHandler(repo)

	api := router.Group("/api")

	landlordGroup := api.Group("/verification",
		middleware.RequireAuth(testSecret),
		middleware.RequireRole("landlord"),
	)
	{
		landlordGroup.POST("", handler.Submit)
		landlordGroup.GET("", handler.GetStatus)
		landlordGroup.GET("/status", handler.GetStatus)
	}

	adminGroup := api.Group("/admin/verifications",
		middleware.RequireAuth(testSecret),
		middleware.RequireRole("admin"),
	)
	{
		adminGroup.GET("", handler.AdminList)
		adminGroup.GET("/:id", handler.AdminGet)
		adminGroup.GET("/:id/document/:docType", handler.AdminServeDocument)
		adminGroup.PATCH("/:id/review", handler.AdminReview)
	}

	return router
}

func TestVerification_SubmissionAndReviewFlow(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	defer os.RemoveAll("storage")

	// Seed users
	_, err := db.Exec(`
		INSERT INTO users (id, role_id, name, email, password)
		VALUES (1, 2, 'Jane Landlord', 'jane@example.com', 'hash'),
		       (2, 3, 'Super Admin', 'admin@example.com', 'hash'),
		       (3, 1, 'John Renter', 'renter@example.com', 'hash');
		INSERT INTO properties (id, landlord_id, title, description, location, price, bedrooms, bathrooms, amenities, status)
		VALUES (50, 1, 'Sunset Villa', 'Desc', 'Kisumu', 40000, 3, 2, 'wifi', 'approved');
	`)
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	router := setupTestRouter(db)
	landlordToken := generateTestToken(1, "landlord")
	adminToken := generateTestToken(2, "admin")
	renterToken := generateTestToken(3, "renter")

	// 1. Initial status -> unverified, can_submit: true
	req, _ := http.NewRequest(http.MethodGet, "/api/verification", nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on status, got %d", w.Code)
	}
	var statusResp LandlordVerificationStatus
	json.Unmarshal(w.Body.Bytes(), &statusResp)
	if statusResp.Status != StatusUnverified || !statusResp.CanSubmit {
		t.Errorf("unexpected initial status: %+v", statusResp)
	}

	// 2. Submit verification without consent -> 400 Bad Request
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writer.WriteField("legal_name", "Jane Akinyi")
	writer.WriteField("id_number", "12345678")
	writer.WriteField("phone", "+254712345678")
	// omit consent
	writer.Close()

	req, _ = http.NewRequest(http.MethodPost, "/api/verification", body)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Data Protection Act") {
		t.Errorf("expected 400 with consent error, got %d: %s", w.Code, w.Body.String())
	}

	// 3. Submit verification with invalid phone -> 400 Bad Request
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	writer.WriteField("legal_name", "Jane Akinyi")
	writer.WriteField("id_number", "12345678")
	writer.WriteField("phone", "invalid-phone")
	writer.WriteField("consent", "true")
	writer.Close()

	req, _ = http.NewRequest(http.MethodPost, "/api/verification", body)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "phone") {
		t.Errorf("expected 400 for bad phone, got %d", w.Code)
	}

	// 4. Submit verification with valid fields and real file bytes (JPG, PNG, PDF)
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	writer.WriteField("legal_name", "Jane Akinyi Odhiambo")
	writer.WriteField("id_number", "87654321")
	writer.WriteField("phone", "+254712345678")
	writer.WriteField("consent", "true")

	// Valid JPEG header
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}
	// Valid PNG header
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
	// Valid PDF header
	pdfBytes := []byte("%PDF-1.4 Fake test PDF content")

	part, _ := writer.CreateFormFile("id_front", "front.jpg")
	part.Write(jpegBytes)
	part, _ = writer.CreateFormFile("id_back", "back.png")
	part.Write(pngBytes)
	part, _ = writer.CreateFormFile("selfie", "selfie.jpg")
	part.Write(jpegBytes)
	part, _ = writer.CreateFormFile("ownership_proof", "deed.pdf")
	part.Write(pdfBytes)
	writer.Close()

	req, _ = http.NewRequest(http.MethodPost, "/api/verification", body)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created on submit verification, got %d: %s", w.Code, w.Body.String())
	}

	var submitResp struct {
		Message string              `json:"message"`
		Request VerificationRequest `json:"request"`
	}
	json.Unmarshal(w.Body.Bytes(), &submitResp)
	vID := submitResp.Request.ID
	if vID == 0 {
		t.Fatalf("expected non-zero verification id")
	}

	// Verify ID number is NEVER returned in response
	if strings.Contains(w.Body.String(), "87654321") {
		t.Errorf("SECURITY ALERT: raw ID number was leaked in API response!")
	}

	// 5. Duplicate submission while pending -> 409 Conflict
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	writer.WriteField("legal_name", "Jane Akinyi")
	writer.WriteField("id_number", "87654321")
	writer.WriteField("phone", "+254712345678")
	writer.WriteField("consent", "true")
	part, _ = writer.CreateFormFile("id_front", "front.jpg")
	part.Write(jpegBytes)
	part, _ = writer.CreateFormFile("id_back", "back.png")
	part.Write(pngBytes)
	part, _ = writer.CreateFormFile("selfie", "selfie.jpg")
	part.Write(jpegBytes)
	part, _ = writer.CreateFormFile("ownership_proof", "deed.pdf")
	part.Write(pdfBytes)
	writer.Close()

	req, _ = http.NewRequest(http.MethodPost, "/api/verification", body)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict for duplicate pending submission, got %d", w.Code)
	}

	// 6. Non-admin forbidden from admin verifications -> 403
	req, _ = http.NewRequest(http.MethodGet, "/api/admin/verifications", nil)
	req.Header.Set("Authorization", "Bearer "+renterToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for renter on admin endpoint, got %d", w.Code)
	}

	// 7. Admin lists verifications -> sees pending
	req, _ = http.NewRequest(http.MethodGet, "/api/admin/verifications", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for admin list, got %d", w.Code)
	}
	var adminListResp struct {
		Verifications []VerificationRequest `json:"verifications"`
	}
	json.Unmarshal(w.Body.Bytes(), &adminListResp)
	if len(adminListResp.Verifications) != 1 {
		t.Errorf("expected 1 verification request in admin list, got %d", len(adminListResp.Verifications))
	}

	// 8. Admin serves document and checks audit log is written
	req, _ = http.NewRequest(http.MethodGet, fmt.Sprintf("/api/admin/verifications/%d/document/id_front", vID), nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK serving document to admin, got %d: %s", w.Code, w.Body.String())
	}

	// Verify audit log recorded document access
	var auditCount int
	db.QueryRow("SELECT COUNT(*) FROM admin_audit_logs WHERE action = 'VIEW_VERIFICATION_DOCUMENT' AND target_id = ?", vID).Scan(&auditCount)
	if auditCount != 1 {
		t.Errorf("expected 1 audit log entry for document view, got %d", auditCount)
	}

	// 9. Document is NEVER served via public /uploads route
	// Find document path on disk: storage/user-documents/1/...
	storedPath := submitResp.Request.IDPhotoFront
	fakePublicURL := "/" + strings.Replace(storedPath, "storage/", "uploads/", 1)
	req, _ = http.NewRequest(http.MethodGet, fakePublicURL, nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("SECURITY FLAW: user document was accessible via public route %s (status %d)", fakePublicURL, w.Code)
	}

	// 10. Admin approves verification
	approveBody, _ := json.Marshal(map[string]any{
		"action":                    "approve",
		"checklist_id_match":        true,
		"checklist_selfie_match":    true,
		"checklist_ownership_match": true,
		"checklist_phone_confirmed": true,
	})
	req, _ = http.NewRequest(http.MethodPatch, fmt.Sprintf("/api/admin/verifications/%d/review", vID), bytes.NewReader(approveBody))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK approving verification, got %d: %s", w.Code, w.Body.String())
	}

	// Verify landlord is now verified in DB
	var vStatus string
	db.QueryRow("SELECT verification_status FROM users WHERE id = 1").Scan(&vStatus)
	if vStatus != StatusVerified {
		t.Errorf("expected landlord status 'verified', got %s", vStatus)
	}

	// 11. Admin revokes verification -> landlord unverified, all listings return to pending
	revokeBody, _ := json.Marshal(map[string]any{"action": "revoke"})
	req, _ = http.NewRequest(http.MethodPatch, fmt.Sprintf("/api/admin/verifications/%d/review", vID), bytes.NewReader(revokeBody))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK revoking verification, got %d", w.Code)
	}

	db.QueryRow("SELECT verification_status FROM users WHERE id = 1").Scan(&vStatus)
	if vStatus != StatusUnverified {
		t.Errorf("expected landlord status 'unverified' after revocation, got %s", vStatus)
	}

	var prop50Status string
	db.QueryRow("SELECT status FROM properties WHERE id = 50").Scan(&prop50Status)
	if prop50Status != "pending" {
		t.Errorf("expected property status 'pending' after landlord revocation, got %s", prop50Status)
	}
}
