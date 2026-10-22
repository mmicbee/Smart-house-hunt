package verification

type ReviewVerificationRequest struct {
	Action                  string `json:"action"` // "approve", "reject", "revoke"
	RejectionReason         string `json:"rejection_reason"`
	ChecklistIDMatch        bool   `json:"checklist_id_match"`
	ChecklistSelfieMatch    bool   `json:"checklist_selfie_match"`
	ChecklistOwnershipMatch bool   `json:"checklist_ownership_match"`
	ChecklistPhoneConfirmed bool   `json:"checklist_phone_confirmed"`
}

type LandlordVerificationStatus struct {
	Status          string               `json:"status"`
	Request         *VerificationRequest `json:"request,omitempty"`
	CanSubmit       bool                 `json:"can_submit"`
	RejectionReason string               `json:"rejection_reason,omitempty"`
}
