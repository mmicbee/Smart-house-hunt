package properties

import (
	"bytes"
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

	"smart-house-hunt/internal/auth"
	"smart-house-hunt/middleware"
)

const testSecret = "test-secret-key"

func init() {
	gin.SetMode(gin.TestMode)
}

func newPropertiesTestRouter(repo *Repository, secret string) *gin.Engine {
	r := gin.New()
	handler := NewHandler(repo)

	r.GET("/properties", handler.ListApproved)
	r.GET("/properties/:id", handler.GetApproved)

	landlord := r.Group("/properties",
		middleware.RequireAuth(secret),
		middleware.RequireRole("landlord"),
	)
	{
		landlord.POST("", handler.Create)
		landlord.GET("/mine", handler.Mine)
		landlord.PUT("/:id", handler.Update)
		landlord.DELETE("/:id", handler.Delete)
		landlord.POST("/:id/images", handler.UploadImage)
		landlord.PATCH("/:id/images/:imageId/cover", handler.SetCoverImage)
		landlord.PATCH("/:id/images/reorder", handler.ReorderImages)
		landlord.DELETE("/:id/images/:imageId", handler.DeleteImage)
	}

	return r
}

func generateTestToken(t *testing.T, userID int64, role string) string {
	t.Helper()
	token, err := auth.GenerateToken(testSecret, userID, role, time.Hour)
	if err != nil {
		t.Fatalf("failed to generate test token: %v", err)
	}
	return token
}

// 1. Ownership Checks (403 for another landlord)
func TestOwnershipChecks(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	// Create property owned by landlord 1
	prop := &Property{
		LandlordID:  1,
		Title:       "Landlord 1 Property",
		Description: "Nice flat",
		Location:    "Nairobi",
		Price:       25000,
		Bedrooms:    2,
		Bathrooms:   1,
		Status:      "pending",
	}
	if err := repo.Create(prop); err != nil {
		t.Fatalf("failed to seed property: %v", err)
	}

	landlord2Token := generateTestToken(t, 2, "landlord")

	// Another landlord attempts to update
	updateBody, _ := json.Marshal(PropertyRequest{
		Title:       "Hacked Title",
		Description: "Updated desc",
		Location:    "Nairobi",
		Price:       30000,
		Bedrooms:    2,
		Bathrooms:   1,
	})
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/properties/%d", prop.ID), bytes.NewReader(updateBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+landlord2Token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 on update by another landlord, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "you can only edit your own listings") {
		t.Errorf("expected ownership error message, got %s", w.Body.String())
	}

	// Another landlord attempts to delete
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/properties/%d", prop.ID), nil)
	req.Header.Set("Authorization", "Bearer "+landlord2Token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 on delete by another landlord, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "you can only delete your own listings") {
		t.Errorf("expected ownership error message, got %s", w.Body.String())
	}

	// Another landlord attempts to upload image
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("image", "test.png")
	part.Write([]byte("image-data"))
	writer.Close()

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlord2Token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 on upload by another landlord, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "you can only add images to your own listings") {
		t.Errorf("expected ownership error message, got %s", w.Body.String())
	}
}

// 2. 404 Not Found Checks
func TestNotFoundChecks(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	landlordToken := generateTestToken(t, 1, "landlord")

	// 404 on missing property for Update
	updateBody, _ := json.Marshal(PropertyRequest{
		Title:       "Valid Title",
		Description: "Valid desc",
		Location:    "Nairobi",
		Price:       20000,
		Bedrooms:    1,
		Bathrooms:   1,
	})
	req := httptest.NewRequest(http.MethodPut, "/properties/9999", bytes.NewReader(updateBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 on update missing property, got %d", w.Code)
	}

	// 404 on missing property for Delete
	req = httptest.NewRequest(http.MethodDelete, "/properties/9999", nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 on delete missing property, got %d", w.Code)
	}

	// 404 on missing property for UploadImage
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("image", "test.png")
	part.Write([]byte("img"))
	writer.Close()
	req = httptest.NewRequest(http.MethodPost, "/properties/9999/images", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 on image upload missing property, got %d", w.Code)
	}

	// 404 on missing property for public Get
	req = httptest.NewRequest(http.MethodGet, "/properties/9999", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 on public get missing property, got %d", w.Code)
	}

	// 404 on non-approved (pending) property for public Get
	pendingProp := &Property{
		LandlordID:  1,
		Title:       "Pending Prop",
		Description: "Pending desc",
		Location:    "Nairobi",
		Price:       20000,
		Bedrooms:    1,
		Bathrooms:   1,
		Status:      "pending",
	}
	_ = repo.Create(pendingProp)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", pendingProp.ID), nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unapproved property on GET /properties/:id, got %d", w.Code)
	}

	// 404 on rejected property
	rejectedProp := &Property{
		LandlordID:  1,
		Title:       "Rejected Prop",
		Description: "Rejected desc",
		Location:    "Nairobi",
		Price:       20000,
		Bedrooms:    1,
		Bathrooms:   1,
		Status:      "rejected",
	}
	_ = repo.Create(rejectedProp)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", rejectedProp.ID), nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for rejected property, got %d", w.Code)
	}
}

// 3. 401 Unauthorized & Role Checks
func TestAuthAndRoleChecks(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/properties"},
		{http.MethodGet, "/properties/mine"},
		{http.MethodPut, "/properties/1"},
		{http.MethodDelete, "/properties/1"},
		{http.MethodPost, "/properties/1/images"},
	}

	// Without token -> 401 Unauthorized
	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for anonymous on %s %s, got %d", ep.method, ep.path, w.Code)
		}
	}

	// With tenant role (wrong role) -> 403 Forbidden
	tenantToken := generateTestToken(t, 99, "tenant")
	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		req.Header.Set("Authorization", "Bearer "+tenantToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("expected 403 for tenant on landlord route %s %s, got %d", ep.method, ep.path, w.Code)
		}
	}
}

// 4. Validation Errors (400 Bad Request)
func TestValidationErrors(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	landlordToken := generateTestToken(t, 1, "landlord")

	testCases := []struct {
		name        string
		req         PropertyRequest
		expectedErr string
	}{
		{
			name:        "empty title",
			req:         PropertyRequest{Title: "", Description: "Desc", Location: "Loc", Price: 10000},
			expectedErr: "title is required",
		},
		{
			name:        "empty description",
			req:         PropertyRequest{Title: "Title", Description: "", Location: "Loc", Price: 10000},
			expectedErr: "description is required",
		},
		{
			name:        "empty location",
			req:         PropertyRequest{Title: "Title", Description: "Desc", Location: "", Price: 10000},
			expectedErr: "location is required",
		},
		{
			name:        "zero price",
			req:         PropertyRequest{Title: "Title", Description: "Desc", Location: "Loc", Price: 0},
			expectedErr: "price must be greater than zero",
		},
		{
			name:        "negative price",
			req:         PropertyRequest{Title: "Title", Description: "Desc", Location: "Loc", Price: -500},
			expectedErr: "price must be greater than zero",
		},
		{
			name:        "negative bedrooms",
			req:         PropertyRequest{Title: "Title", Description: "Desc", Location: "Loc", Price: 10000, Bedrooms: -1},
			expectedErr: "bedrooms cannot be negative",
		},
		{
			name:        "negative bathrooms",
			req:         PropertyRequest{Title: "Title", Description: "Desc", Location: "Loc", Price: 10000, Bathrooms: -1},
			expectedErr: "bathrooms cannot be negative",
		},
	}

	for _, tc := range testCases {
		t.Run("Create "+tc.name, func(t *testing.T) {
			b, _ := json.Marshal(tc.req)
			req := httptest.NewRequest(http.MethodPost, "/properties", bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+landlordToken)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d (%s)", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tc.expectedErr) {
				t.Errorf("expected error containing %q, got %s", tc.expectedErr, w.Body.String())
			}
		})
	}

	// Malformed JSON
	t.Run("Malformed JSON", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/properties", strings.NewReader("not-json"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for malformed json, got %d", w.Code)
		}
	})

	// Non-numeric ID parameters
	t.Run("Non-numeric IDs", func(t *testing.T) {
		// PUT
		req := httptest.NewRequest(http.MethodPut, "/properties/abc", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for non-numeric ID on PUT, got %d", w.Code)
		}

		// DELETE
		req = httptest.NewRequest(http.MethodDelete, "/properties/abc", nil)
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for non-numeric ID on DELETE, got %d", w.Code)
		}

		// GET
		req = httptest.NewRequest(http.MethodGet, "/properties/abc", nil)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for non-numeric ID on GET, got %d", w.Code)
		}

		// POST images
		req = httptest.NewRequest(http.MethodPost, "/properties/abc/images", nil)
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for non-numeric ID on image upload, got %d", w.Code)
		}
	})

	// Image upload validations
	t.Run("Image upload invalid extension", func(t *testing.T) {
		prop := &Property{
			LandlordID:  1,
			Title:       "Photo Prop",
			Description: "Desc",
			Location:    "Loc",
			Price:       10000,
		}
		_ = repo.Create(prop)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		part, _ := writer.CreateFormFile("image", "document.pdf")
		part.Write([]byte("%PDF-fake"))
		writer.Close()

		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for pdf image, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "only jpg, png, or webp images are supported") {
			t.Errorf("expected unsupported type error, got %s", w.Body.String())
		}
	})

	t.Run("Image upload missing file", func(t *testing.T) {
		prop := &Property{
			LandlordID:  1,
			Title:       "Photo Prop 2",
			Description: "Desc",
			Location:    "Loc",
			Price:       10000,
		}
		_ = repo.Create(prop)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.Close()

		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+landlordToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for missing file, got %d", w.Code)
		}
	})
}

// 5. Full lifecycle and approved visibility tests
func TestPropertyLifecycleAndApprovedListing(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	defer os.RemoveAll("storage")

	landlordToken := generateTestToken(t, 1, "landlord")

	// 1. Create property
	createJSON := `{
		"title": "Modern 2-Bedroom Apartment",
		"description": "Quiet neighborhood with 24/7 security",
		"location": "Kakamega CBD",
		"price": 22000,
		"bedrooms": 2,
		"bathrooms": 1,
		"amenities": "wifi,parking,water"
	}`
	req := httptest.NewRequest(http.MethodPost, "/properties", strings.NewReader(createJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create, got %d (%s)", w.Code, w.Body.String())
	}
	var created PropertyResponse
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("failed to decode created property: %v", err)
	}
	if created.ID == 0 || created.Status != "pending" {
		t.Errorf("unexpected created property response: %+v", created)
	}

	// 2. View own listings (GET /properties/mine)
	req = httptest.NewRequest(http.MethodGet, "/properties/mine", nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on /properties/mine, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Modern 2-Bedroom Apartment") {
		t.Errorf("expected created property in /properties/mine, got %s", w.Body.String())
	}

	// 3. Public list (GET /properties) should NOT show pending property
	req = httptest.NewRequest(http.MethodGet, "/properties", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /properties, got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "Modern 2-Bedroom Apartment") {
		t.Errorf("pending property should not appear in public list: %s", w.Body.String())
	}

	// 4. Public details (GET /properties/:id) should return 404 for pending
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", created.ID), nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for pending property details, got %d", w.Code)
	}

	// 5. Update property status directly to 'approved' (as an admin would)
	_, err := db.Exec("UPDATE properties SET status = 'approved' WHERE id = ?", created.ID)
	if err != nil {
		t.Fatalf("failed to approve property: %v", err)
	}

	// 6. Upload 3 images (minimum 3) to the approved property
	imgBody := &bytes.Buffer{}
	imgWriter := multipart.NewWriter(imgBody)
	jpegStub := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00}
	for i := 1; i <= 3; i++ {
		part, _ := imgWriter.CreateFormFile("images", fmt.Sprintf("house%d.jpg", i))
		part.Write(jpegStub)
	}
	imgWriter.Close()

	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", created.ID), imgBody)
	req.Header.Set("Content-Type", imgWriter.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 on image upload, got %d (%s)", w.Code, w.Body.String())
	}

	// 7. Public list (GET /properties) should now show the approved property
	req = httptest.NewRequest(http.MethodGet, "/properties", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /properties, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Modern 2-Bedroom Apartment") {
		t.Errorf("approved property missing from public list: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "house.jpg") && !strings.Contains(w.Body.String(), "uploads/property-images") {
		t.Errorf("uploaded image missing from public property item: %s", w.Body.String())
	}

	// 8. Public details (GET /properties/:id) should return 200 with property and images
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", created.ID), nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on approved property details, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Modern 2-Bedroom Apartment") {
		t.Errorf("property title missing from details: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "uploads/property-images") {
		t.Errorf("property image missing from details: %s", w.Body.String())
	}

	// 9. Update property
	updateJSON := `{
		"title": "Renovated 2-Bedroom Apartment",
		"description": "Quiet neighborhood with 24/7 security",
		"location": "Kakamega CBD",
		"price": 24000,
		"bedrooms": 2,
		"bathrooms": 2,
		"amenities": "wifi,parking,water,balcony"
	}`
	req = httptest.NewRequest(http.MethodPut, fmt.Sprintf("/properties/%d", created.ID), strings.NewReader(updateJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d (%s)", w.Code, w.Body.String())
	}

	// 10. Delete property
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/properties/%d", created.ID), nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d (%s)", w.Code, w.Body.String())
	}

	// 11. Public details after delete returns 404
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", created.ID), nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 after property deletion, got %d", w.Code)
	}
}

func TestHandlerListApprovedFilters(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	p1 := &Property{LandlordID: 1, Title: "Mombasa Beach Villa", Description: "Ocean view", Location: "Nyali, Mombasa", Price: 50000, Bedrooms: 3, Bathrooms: 2, Amenities: "wifi, pool", Status: "approved"}
	p2 := &Property{LandlordID: 1, Title: "Nairobi Studio", Description: "Cozy", Location: "Westlands, Nairobi", Price: 18000, Bedrooms: 1, Bathrooms: 1, Amenities: "wifi", Status: "approved"}
	_ = repo.Create(p1)
	_ = repo.Create(p2)

	// Filter location
	req := httptest.NewRequest(http.MethodGet, "/properties?location=mombasa", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var res struct {
		Properties []PropertyListItem `json:"properties"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if len(res.Properties) != 1 || res.Properties[0].Title != "Mombasa Beach Villa" {
		t.Errorf("unexpected location filter response: %+v", res)
	}

	// Filter price range
	req = httptest.NewRequest(http.MethodGet, "/properties?min_price=10000&max_price=20000", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	res.Properties = nil
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Properties) != 1 || res.Properties[0].Title != "Nairobi Studio" {
		t.Errorf("unexpected price filter response: %+v", res)
	}

	// Invalid price error
	req = httptest.NewRequest(http.MethodGet, "/properties?min_price=50000&max_price=20000", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for min > max price, got %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/properties?min_price=abc", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid min_price, got %d", w.Code)
	}

	// Filter by property_type
	req = httptest.NewRequest(http.MethodGet, "/properties?property_type=studio", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for property_type filter, got %d", w.Code)
	}
	res.Properties = nil
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Properties) != 1 || res.Properties[0].Title != "Nairobi Studio" {
		t.Errorf("unexpected property_type filter response: %+v", res)
	}
}

func TestImageUploadAndManagement(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	defer os.RemoveAll("storage")

	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)
	landlordToken := generateTestToken(t, 1, "landlord")
	otherToken := generateTestToken(t, 2, "landlord")

	prop := &Property{
		LandlordID:   1,
		Title:        "Milimani Manor",
		Description:  "Spacious home",
		Location:     "Milimani, Kisumu",
		Price:        45000,
		PropertyType: "house",
		Status:       "approved",
		Availability: "available",
	}
	if err := repo.Create(prop); err != nil {
		t.Fatalf("failed to create property: %v", err)
	}

	// 1. SVG placeholder fallback when 0 photos
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/properties/%d", prop.ID), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for approved property details, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "placeholders/house.svg") {
		t.Errorf("expected SVG placeholder fallback when no photos exist, got %s", w.Body.String())
	}

	jpegStub := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
	// JPEG with APP1 EXIF marker containing GPS string
	jpegWithExif := []byte{
		0xFF, 0xD8, // SOI
		0xFF, 0xE1, 0x00, 0x10, 'E', 'x', 'i', 'f', 0x00, 0x00, 'G', 'P', 'S', '-', 'L', 'A', 'T', '1',
		0xFF, 0xDA, 0x00, 0x04, 0x00, 0x00, // SOS
	}
	pngStub := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R'}
	webpStub := []byte{'R', 'I', 'F', 'F', 0x14, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' ', 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

	// 2. Fewer than 3 photos on initial upload -> 400
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for i := 1; i <= 2; i++ {
		p, _ := writer.CreateFormFile("images", fmt.Sprintf("img%d.jpg", i))
		p.Write(jpegStub)
	}
	writer.Close()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "minimum 3") {
		t.Errorf("expected 400 for <3 photos, got %d (%s)", w.Code, w.Body.String())
	}

	// 3. Disguised GIF with .jpg filename -> rejected by byte sniffing
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	p1, _ := writer.CreateFormFile("images", "one.jpg")
	p1.Write(jpegStub)
	p2, _ := writer.CreateFormFile("images", "two.png")
	p2.Write(pngStub)
	p3, _ := writer.CreateFormFile("images", "fake_gif.jpg")
	p3.Write([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"))
	writer.Close()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for GIF bytes disguised as .jpg, got %d (%s)", w.Code, w.Body.String())
	}

	// 4. More than 10 photos -> 400
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	for i := 1; i <= 11; i++ {
		p, _ := writer.CreateFormFile("images", fmt.Sprintf("img%d.jpg", i))
		p.Write(jpegStub)
	}
	writer.Close()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "maximum 10") {
		t.Errorf("expected 400 for >10 photos, got %d (%s)", w.Code, w.Body.String())
	}

	// 5. Upload 3 valid images (JPEG with EXIF, PNG, WebP) -> 201
	body = &bytes.Buffer{}
	writer = multipart.NewWriter(body)
	pa, _ := writer.CreateFormFile("images", "exif.jpg")
	pa.Write(jpegWithExif)
	pb, _ := writer.CreateFormFile("images", "living.png")
	pb.Write(pngStub)
	pc, _ := writer.CreateFormFile("images", "kitchen.webp")
	pc.Write(webpStub)
	writer.Close()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/properties/%d/images", prop.ID), body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for 3 valid images, got %d (%s)", w.Code, w.Body.String())
	}
	var uploadResp struct {
		Images []PropertyImage `json:"images"`
	}
	json.Unmarshal(w.Body.Bytes(), &uploadResp)
	if len(uploadResp.Images) != 3 {
		t.Fatalf("expected 3 uploaded images, got %d", len(uploadResp.Images))
	}

	// Verify EXIF GPS bytes stripped from first saved file & random filename used
	disk0 := strings.Replace(uploadResp.Images[0].FilePath, "uploads/", "storage/", 1)
	savedBytes, err := os.ReadFile(disk0)
	if err != nil {
		t.Fatalf("expected saved file at %s: %v", disk0, err)
	}
	if strings.Contains(string(savedBytes), "GPS-LAT1") {
		t.Errorf("EXIF GPS data was not stripped from saved JPEG")
	}
	if strings.Contains(uploadResp.Images[0].FilePath, "exif.jpg") {
		t.Errorf("expected random filename instead of original filename, got %s", uploadResp.Images[0].FilePath)
	}

	// 6. Set cover image to 3rd image
	img3ID := uploadResp.Images[2].ID
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/properties/%d/images/%d/cover", prop.ID, img3ID), nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 setting cover image, got %d (%s)", w.Code, w.Body.String())
	}

	// 7. Reorder images
	reorderPayload, _ := json.Marshal(ReorderImagesRequest{
		ImageIDs: []int64{uploadResp.Images[2].ID, uploadResp.Images[1].ID, uploadResp.Images[0].ID},
	})
	req = httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/properties/%d/images/reorder", prop.ID), bytes.NewReader(reorderPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 reordering images, got %d", w.Code)
	}

	imgs, _ := repo.ListImagesByProperty(prop.ID)
	if !imgs[0].IsCover || imgs[0].ID != img3ID {
		t.Errorf("expected image %d to be cover and first, got %+v", img3ID, imgs[0])
	}

	// 8. Non-owner cannot delete image -> 403
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/properties/%d/images/%d", prop.ID, uploadResp.Images[0].ID), nil)
	req.Header.Set("Authorization", "Bearer "+otherToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for non-owner deleting image, got %d", w.Code)
	}

	// 9. Owner deletes image -> deletes DB row AND file on disk
	req = httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/properties/%d/images/%d", prop.ID, uploadResp.Images[0].ID), nil)
	req.Header.Set("Authorization", "Bearer "+landlordToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting image, got %d", w.Code)
	}
	if _, err := os.Stat(disk0); !os.IsNotExist(err) {
		t.Errorf("expected image file %s to be deleted from disk", disk0)
	}
}

func TestVerifiedLandlordAutoApproval(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)
	router := newPropertiesTestRouter(repo, testSecret)

	_, err := db.Exec(`
		INSERT INTO users (id, name, email, password_hash, role_id, verification_status)
		VALUES (10, 'Unverified Landlord', 'unverified@example.com', 'h', 2, 'unverified'),
		       (11, 'Verified Landlord', 'verified@example.com', 'h', 2, 'verified');
	`)
	if err != nil {
		t.Fatalf("failed to seed users: %v", err)
	}

	unverifiedToken := generateTestToken(t, 10, "landlord")
	verifiedToken := generateTestToken(t, 11, "landlord")

	payload := `{"title":"Kisumu Pad","description":"Nice","location":"Milimani","price":20000,"bedrooms":1,"bathrooms":1,"amenities":"wifi"}`

	// Unverified -> pending
	req := httptest.NewRequest(http.MethodPost, "/properties", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+unverifiedToken)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Code)
	}
	var res1 PropertyResponse
	json.Unmarshal(w.Body.Bytes(), &res1)
	if res1.Status != "pending" {
		t.Errorf("expected pending status for unverified landlord, got %s", res1.Status)
	}

	// Verified -> approved
	req = httptest.NewRequest(http.MethodPost, "/properties", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+verifiedToken)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Code)
	}
	var res2 PropertyResponse
	json.Unmarshal(w.Body.Bytes(), &res2)
	if res2.Status != "approved" {
		t.Errorf("expected approved status for verified landlord, got %s", res2.Status)
	}
}
