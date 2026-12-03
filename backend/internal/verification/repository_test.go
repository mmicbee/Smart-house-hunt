package verification

import (
	"database/sql"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}

	schema := `
	CREATE TABLE roles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE
	);
	INSERT INTO roles (id, name) VALUES (1, 'tenant'), (2, 'landlord'), (3, 'admin');

	CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		role_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		email TEXT NOT NULL UNIQUE,
		password TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'active',
		verification_status TEXT NOT NULL DEFAULT 'unverified',
		phone TEXT DEFAULT '',
		id_number_hash TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE properties (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		landlord_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		description TEXT NOT NULL,
		location TEXT NOT NULL,
		price INTEGER NOT NULL,
		bedrooms INTEGER NOT NULL,
		bathrooms INTEGER NOT NULL,
		amenities TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		availability TEXT NOT NULL DEFAULT 'available',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE verification_requests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		legal_name TEXT NOT NULL,
		id_number_hash TEXT NOT NULL,
		phone TEXT NOT NULL,
		ownership_proof_type TEXT NOT NULL DEFAULT 'title_deed',
		id_photo_front TEXT NOT NULL,
		id_photo_back TEXT NOT NULL,
		selfie_photo TEXT NOT NULL,
		ownership_proof TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review', 'verified', 'rejected')),
		rejection_reason TEXT DEFAULT '',
		checklist_id_match INTEGER NOT NULL DEFAULT 0,
		checklist_selfie_match INTEGER NOT NULL DEFAULT 0,
		checklist_ownership_match INTEGER NOT NULL DEFAULT 0,
		checklist_phone_confirmed INTEGER NOT NULL DEFAULT 0,
		reviewed_by INTEGER,
		consent_given_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE admin_audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		admin_id INTEGER NOT NULL,
		action TEXT NOT NULL,
		target_type TEXT NOT NULL,
		target_id INTEGER NOT NULL,
		details TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`

	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("failed to create test schema: %v", err)
	}

	return db
}

func TestVerificationRepository_Lifecycle(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewRepository(db)

	// Seed landlord and admin
	_, err := db.Exec(`
		INSERT INTO users (id, role_id, name, email, password)
		VALUES (1, 2, 'Jane Landlord', 'jane@example.com', 'hash'),
		       (2, 3, 'Super Admin', 'admin@example.com', 'hash');
		INSERT INTO properties (id, landlord_id, title, description, location, price, bedrooms, bathrooms, amenities, status)
		VALUES (101, 1, 'Lakeside Flat', 'Desc', 'Kisumu', 25000, 2, 2, 'wifi', 'approved');
	`)
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	// 1. Create verification request
	req := &VerificationRequest{
		UserID:         1,
		LegalName:      "Jane Akinyi Odhiambo",
		IDNumberHash:   hashIDNumber("12345678"),
		Phone:          "+254712345678",
		IDPhotoFront:   "storage/user-documents/1/front.jpg",
		IDPhotoBack:    "storage/user-documents/1/back.jpg",
		SelfiePhoto:    "storage/user-documents/1/selfie.jpg",
		OwnershipProof: "storage/user-documents/1/deed.pdf",
		Status:         StatusPendingReview,
	}

	if err := repo.Create(req); err != nil {
		t.Fatalf("create verification failed: %v", err)
	}
	if req.ID == 0 {
		t.Errorf("expected non-zero ID")
	}

	// Check user verification_status updated to pending_review
	var userStatus string
	db.QueryRow("SELECT verification_status FROM users WHERE id = 1").Scan(&userStatus)
	if userStatus != "pending_review" {
		t.Errorf("expected user status pending_review, got %s", userStatus)
	}

	// 2. GetLatestByUserID
	latest, err := repo.GetLatestByUserID(1)
	if err != nil || latest == nil {
		t.Fatalf("failed to get latest verification: %v", err)
	}
	if latest.LegalName != "Jane Akinyi Odhiambo" {
		t.Errorf("unexpected legal name: %s", latest.LegalName)
	}
	if !strings.HasPrefix(latest.IDNumberMasked, "ID-******") {
		t.Errorf("expected masked ID number, got %s", latest.IDNumberMasked)
	}

	// 3. Admin list
	list, err := repo.List("pending_review")
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 pending verification, got %d", len(list))
	}

	// 4. Admin Approve
	review := ReviewVerificationRequest{
		Action:                  "approve",
		ChecklistIDMatch:        true,
		ChecklistSelfieMatch:    true,
		ChecklistOwnershipMatch: true,
		ChecklistPhoneConfirmed: true,
	}
	if err := repo.Approve(req.ID, 2, review); err != nil {
		t.Fatalf("approve failed: %v", err)
	}

	db.QueryRow("SELECT verification_status FROM users WHERE id = 1").Scan(&userStatus)
	if userStatus != "verified" {
		t.Errorf("expected user status verified after approval, got %s", userStatus)
	}

	// 5. Admin Revoke -> returns listings to pending!
	if err := repo.Revoke(req.ID, 2); err != nil {
		t.Fatalf("revoke failed: %v", err)
	}

	db.QueryRow("SELECT verification_status FROM users WHERE id = 1").Scan(&userStatus)
	if userStatus != "unverified" {
		t.Errorf("expected user status unverified after revocation, got %s", userStatus)
	}

	var propStatus string
	db.QueryRow("SELECT status FROM properties WHERE id = 101").Scan(&propStatus)
	if propStatus != "pending" {
		t.Errorf("expected property to return to pending after landlord verification revoked, got %s", propStatus)
	}
}
