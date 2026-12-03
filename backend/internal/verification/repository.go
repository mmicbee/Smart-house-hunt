package verification

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

var (
	ErrVerificationNotFound = errors.New("verification request not found")
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(req *VerificationRequest) error {
	if req.OwnershipProofType == "" {
		req.OwnershipProofType = "title_deed"
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `
		INSERT INTO verification_requests (
			user_id, legal_name, id_number_hash, phone, ownership_proof_type,
			id_photo_front, id_photo_back, selfie_photo, ownership_proof,
			status, consent_given_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending_review', ?)
		RETURNING id, status, created_at, updated_at
	`

	if err := tx.QueryRow(
		query,
		req.UserID,
		req.LegalName,
		req.IDNumberHash,
		req.Phone,
		req.OwnershipProofType,
		req.IDPhotoFront,
		req.IDPhotoBack,
		req.SelfiePhoto,
		req.OwnershipProof,
		time.Now(),
	).Scan(
		&req.ID,
		&req.Status,
		&req.CreatedAt,
		&req.UpdatedAt,
	); err != nil {
		return err
	}

	// Update user verification status to pending_review
	_, err = tx.Exec(`
		UPDATE users
		SET verification_status = 'pending_review', phone = ?, id_number_hash = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, req.Phone, req.IDNumberHash, req.UserID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (r *Repository) GetLatestByUserID(userID int64) (*VerificationRequest, error) {
	query := `
		SELECT
			vr.id, vr.user_id, COALESCE(u.name, ''), COALESCE(u.email, ''),
			vr.legal_name, vr.id_number_hash, vr.phone, COALESCE(vr.ownership_proof_type, 'title_deed'),
			vr.id_photo_front, vr.id_photo_back, vr.selfie_photo, vr.ownership_proof,
			vr.status, COALESCE(vr.rejection_reason, ''),
			COALESCE(vr.checklist_id_match, 0),
			COALESCE(vr.checklist_selfie_match, 0),
			COALESCE(vr.checklist_ownership_match, 0),
			COALESCE(vr.checklist_phone_confirmed, 0),
			vr.reviewed_by, vr.consent_given_at, vr.created_at, vr.updated_at
		FROM verification_requests vr
		LEFT JOIN users u ON vr.user_id = u.id
		WHERE vr.user_id = ?
		ORDER BY vr.id DESC
		LIMIT 1
	`

	var vr VerificationRequest
	var idMatch, selfieMatch, ownMatch, phoneMatch int
	err := r.db.QueryRow(query, userID).Scan(
		&vr.ID,
		&vr.UserID,
		&vr.LandlordName,
		&vr.LandlordEmail,
		&vr.LegalName,
		&vr.IDNumberHash,
		&vr.Phone,
		&vr.OwnershipProofType,
		&vr.IDPhotoFront,
		&vr.IDPhotoBack,
		&vr.SelfiePhoto,
		&vr.OwnershipProof,
		&vr.Status,
		&vr.RejectionReason,
		&idMatch,
		&selfieMatch,
		&ownMatch,
		&phoneMatch,
		&vr.ReviewedBy,
		&vr.ConsentGivenAt,
		&vr.CreatedAt,
		&vr.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrVerificationNotFound
	}
	if err != nil {
		return nil, err
	}

	vr.ChecklistIDMatch = (idMatch == 1)
	vr.ChecklistSelfieMatch = (selfieMatch == 1)
	vr.ChecklistOwnershipMatch = (ownMatch == 1)
	vr.ChecklistPhoneConfirmed = (phoneMatch == 1)
	vr.IDNumberMasked = maskHash(vr.IDNumberHash)

	return &vr, nil
}

func (r *Repository) FindByID(id int64) (*VerificationRequest, error) {
	query := `
		SELECT
			vr.id, vr.user_id, COALESCE(u.name, ''), COALESCE(u.email, ''),
			vr.legal_name, vr.id_number_hash, vr.phone, COALESCE(vr.ownership_proof_type, 'title_deed'),
			vr.id_photo_front, vr.id_photo_back, vr.selfie_photo, vr.ownership_proof,
			vr.status, COALESCE(vr.rejection_reason, ''),
			COALESCE(vr.checklist_id_match, 0),
			COALESCE(vr.checklist_selfie_match, 0),
			COALESCE(vr.checklist_ownership_match, 0),
			COALESCE(vr.checklist_phone_confirmed, 0),
			vr.reviewed_by, vr.consent_given_at, vr.created_at, vr.updated_at
		FROM verification_requests vr
		LEFT JOIN users u ON vr.user_id = u.id
		WHERE vr.id = ?
	`

	var vr VerificationRequest
	var idMatch, selfieMatch, ownMatch, phoneMatch int
	err := r.db.QueryRow(query, id).Scan(
		&vr.ID,
		&vr.UserID,
		&vr.LandlordName,
		&vr.LandlordEmail,
		&vr.LegalName,
		&vr.IDNumberHash,
		&vr.Phone,
		&vr.OwnershipProofType,
		&vr.IDPhotoFront,
		&vr.IDPhotoBack,
		&vr.SelfiePhoto,
		&vr.OwnershipProof,
		&vr.Status,
		&vr.RejectionReason,
		&idMatch,
		&selfieMatch,
		&ownMatch,
		&phoneMatch,
		&vr.ReviewedBy,
		&vr.ConsentGivenAt,
		&vr.CreatedAt,
		&vr.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrVerificationNotFound
	}
	if err != nil {
		return nil, err
	}

	vr.ChecklistIDMatch = (idMatch == 1)
	vr.ChecklistSelfieMatch = (selfieMatch == 1)
	vr.ChecklistOwnershipMatch = (ownMatch == 1)
	vr.ChecklistPhoneConfirmed = (phoneMatch == 1)
	vr.IDNumberMasked = maskHash(vr.IDNumberHash)

	return &vr, nil
}

func (r *Repository) List(status string) ([]VerificationRequest, error) {
	query := `
		SELECT
			vr.id, vr.user_id, COALESCE(u.name, ''), COALESCE(u.email, ''),
			vr.legal_name, vr.id_number_hash, vr.phone, COALESCE(vr.ownership_proof_type, 'title_deed'),
			vr.id_photo_front, vr.id_photo_back, vr.selfie_photo, vr.ownership_proof,
			vr.status, COALESCE(vr.rejection_reason, ''),
			COALESCE(vr.checklist_id_match, 0),
			COALESCE(vr.checklist_selfie_match, 0),
			COALESCE(vr.checklist_ownership_match, 0),
			COALESCE(vr.checklist_phone_confirmed, 0),
			vr.reviewed_by, vr.consent_given_at, vr.created_at, vr.updated_at
		FROM verification_requests vr
		LEFT JOIN users u ON vr.user_id = u.id
		WHERE 1=1
	`
	var args []any
	if s := strings.TrimSpace(status); s != "" {
		query += " AND LOWER(vr.status) = ?"
		args = append(args, strings.ToLower(s))
	}
	query += " ORDER BY vr.id DESC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]VerificationRequest, 0)
	for rows.Next() {
		var vr VerificationRequest
		var idMatch, selfieMatch, ownMatch, phoneMatch int
		if err := rows.Scan(
			&vr.ID,
			&vr.UserID,
			&vr.LandlordName,
			&vr.LandlordEmail,
			&vr.LegalName,
			&vr.IDNumberHash,
			&vr.Phone,
			&vr.OwnershipProofType,
			&vr.IDPhotoFront,
			&vr.IDPhotoBack,
			&vr.SelfiePhoto,
			&vr.OwnershipProof,
			&vr.Status,
			&vr.RejectionReason,
			&idMatch,
			&selfieMatch,
			&ownMatch,
			&phoneMatch,
			&vr.ReviewedBy,
			&vr.ConsentGivenAt,
			&vr.CreatedAt,
			&vr.UpdatedAt,
		); err != nil {
			return nil, err
		}
		vr.ChecklistIDMatch = (idMatch == 1)
		vr.ChecklistSelfieMatch = (selfieMatch == 1)
		vr.ChecklistOwnershipMatch = (ownMatch == 1)
		vr.ChecklistPhoneConfirmed = (phoneMatch == 1)
		vr.IDNumberMasked = maskHash(vr.IDNumberHash)
		list = append(list, vr)
	}

	return list, rows.Err()
}

func (r *Repository) Approve(id int64, adminID int64, req ReviewVerificationRequest) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRow("SELECT user_id FROM verification_requests WHERE id = ?", id).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrVerificationNotFound
	}
	if err != nil {
		return err
	}

	idMatch := boolToInt(req.ChecklistIDMatch)
	selfieMatch := boolToInt(req.ChecklistSelfieMatch)
	ownMatch := boolToInt(req.ChecklistOwnershipMatch)
	phoneMatch := boolToInt(req.ChecklistPhoneConfirmed)

	_, err = tx.Exec(`
		UPDATE verification_requests
		SET status = 'verified', rejection_reason = '',
			checklist_id_match = ?, checklist_selfie_match = ?,
			checklist_ownership_match = ?, checklist_phone_confirmed = ?,
			reviewed_by = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, idMatch, selfieMatch, ownMatch, phoneMatch, adminID, id)
	if err != nil {
		return err
	}

	_, err = tx.Exec(`
		UPDATE users
		SET verification_status = 'verified', updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, userID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (r *Repository) Reject(id int64, adminID int64, reason string, req ReviewVerificationRequest) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRow("SELECT user_id FROM verification_requests WHERE id = ?", id).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrVerificationNotFound
	}
	if err != nil {
		return err
	}

	idMatch := boolToInt(req.ChecklistIDMatch)
	selfieMatch := boolToInt(req.ChecklistSelfieMatch)
	ownMatch := boolToInt(req.ChecklistOwnershipMatch)
	phoneMatch := boolToInt(req.ChecklistPhoneConfirmed)

	_, err = tx.Exec(`
		UPDATE verification_requests
		SET status = 'rejected', rejection_reason = ?,
			checklist_id_match = ?, checklist_selfie_match = ?,
			checklist_ownership_match = ?, checklist_phone_confirmed = ?,
			reviewed_by = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, reason, idMatch, selfieMatch, ownMatch, phoneMatch, adminID, id)
	if err != nil {
		return err
	}

	_, err = tx.Exec(`
		UPDATE users
		SET verification_status = 'rejected', updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, userID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (r *Repository) Revoke(id int64, adminID int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRow("SELECT user_id FROM verification_requests WHERE id = ?", id).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrVerificationNotFound
	}
	if err != nil {
		return err
	}

	_, err = tx.Exec(`
		UPDATE verification_requests
		SET status = 'rejected', rejection_reason = 'Verification revoked by administrator',
			reviewed_by = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, adminID, id)
	if err != nil {
		return err
	}

	_, err = tx.Exec(`
		UPDATE users
		SET verification_status = 'unverified', updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, userID)
	if err != nil {
		return err
	}

	// All of that landlord's listings return to pending!
	_, err = tx.Exec(`
		UPDATE properties
		SET status = 'pending', updated_at = CURRENT_TIMESTAMP
		WHERE landlord_id = ?
	`, userID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (r *Repository) LogAudit(adminID int64, action, targetType string, targetID int64, details string) error {
	_, err := r.db.Exec(`
		INSERT INTO admin_audit_logs (admin_id, action, target_type, target_id, details)
		VALUES (?, ?, ?, ?, ?)
	`, adminID, action, targetType, targetID, details)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func maskHash(hash string) string {
	if len(hash) < 6 {
		return "******"
	}
	return "ID-******" + hash[len(hash)-4:]
}
