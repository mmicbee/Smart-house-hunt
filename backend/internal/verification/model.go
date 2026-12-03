package verification

import "time"

const (
	StatusUnverified    = "unverified"
	StatusPendingReview = "pending_review"
	StatusVerified      = "verified"
	StatusRejected      = "rejected"
)

type VerificationRequest struct {
	ID                      int64     `json:"id"`
	UserID                  int64     `json:"user_id"`
	LandlordName            string    `json:"landlord_name,omitempty"`
	LandlordEmail           string    `json:"landlord_email,omitempty"`
	LegalName               string    `json:"legal_name"`
	IDNumberMasked          string    `json:"id_number_masked"`
	IDNumberHash            string    `json:"-"`
	Phone                   string    `json:"phone"`
	IDPhotoFront            string    `json:"id_photo_front"`
	IDPhotoBack             string    `json:"id_photo_back"`
	SelfiePhoto             string    `json:"selfie_photo"`
	OwnershipProof          string    `json:"ownership_proof"`
	OwnershipProofType      string    `json:"ownership_proof_type"`
	Status                  string    `json:"status"`
	RejectionReason         string    `json:"rejection_reason,omitempty"`
	ChecklistIDMatch        bool      `json:"checklist_id_match"`
	ChecklistSelfieMatch    bool      `json:"checklist_selfie_match"`
	ChecklistOwnershipMatch bool      `json:"checklist_ownership_match"`
	ChecklistPhoneConfirmed bool      `json:"checklist_phone_confirmed"`
	ReviewedBy              *int64    `json:"reviewed_by,omitempty"`
	ConsentGivenAt          time.Time `json:"consent_given_at"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}
