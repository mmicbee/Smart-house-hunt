package verification

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-house-hunt/middleware"
)

const maxDocumentSize = 5 << 20 // 5 MB

type Handler struct {
	repo *Repository
}

func NewHandler(repo *Repository) *Handler {
	return &Handler{repo: repo}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashIDNumber(id string) string {
	hash := sha256.Sum256([]byte(strings.TrimSpace(id)))
	return hex.EncodeToString(hash[:])
}

// Kenyan phone validation: +254..., 254..., 07..., 01...
var kenyanPhoneRegex = regexp.MustCompile(`^(?:\+254|254|0)?(7|1)\d{8}$`)

func validateKenyanPhone(phone string) bool {
	clean := strings.ReplaceAll(strings.TrimSpace(phone), " ", "")
	clean = strings.ReplaceAll(clean, "-", "")
	return kenyanPhoneRegex.MatchString(clean)
}

func detectDocType(buf []byte) (string, string, error) {
	if len(buf) < 4 {
		return "", "", errors.New("file too short")
	}

	// PDF check: starts with %PDF
	if string(buf[:4]) == "%PDF" {
		return "application/pdf", ".pdf", nil
	}

	ct := http.DetectContentType(buf)
	switch {
	case strings.HasPrefix(ct, "image/jpeg"):
		return "image/jpeg", ".jpg", nil
	case strings.HasPrefix(ct, "image/png"):
		return "image/png", ".png", nil
	case strings.HasPrefix(ct, "application/pdf"):
		return "application/pdf", ".pdf", nil
	default:
		return "", "", errors.New("only jpg, png and pdf documents are allowed")
	}
}

func (h *Handler) Submit(c *gin.Context) {
	userID := c.GetInt64(middleware.ContextUserID)

	// Check if already pending or verified
	existing, err := h.repo.GetLatestByUserID(userID)
	if err == nil && existing != nil {
		if existing.Status == StatusPendingReview {
			c.JSON(http.StatusConflict, gin.H{"message": "verification request is already pending review"})
			return
		}
		if existing.Status == StatusVerified {
			c.JSON(http.StatusBadRequest, gin.H{"message": "landlord account is already verified"})
			return
		}
	}

	legalName := strings.TrimSpace(c.Request.FormValue("legal_name"))
	if legalName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "full legal name is required"})
		return
	}

	idNumber := strings.TrimSpace(c.Request.FormValue("id_number"))
	if idNumber == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "national ID or passport number is required"})
		return
	}

	phone := strings.TrimSpace(c.Request.FormValue("phone"))
	if phone == "" || !validateKenyanPhone(phone) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "a valid Kenyan phone number is required (e.g. +254712345678 or 0712345678)"})
		return
	}

	proofType := strings.ToLower(strings.TrimSpace(c.Request.FormValue("ownership_proof_type")))
	if proofType == "" {
		proofType = "title_deed"
	}
	switch proofType {
	case "title_deed", "rates_receipt", "lease_agreement", "management_agreement", "owners_letter":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"message": "ownership_proof_type must be one of: title_deed, rates_receipt, lease_agreement, management_agreement, owners_letter"})
		return
	}

	consent := strings.ToLower(strings.TrimSpace(c.Request.FormValue("consent")))
	if consent != "true" && consent != "1" && consent != "yes" && consent != "on" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "you must accept the Data Protection Act consent notice to submit verification documents"})
		return
	}

	// Document files
	docFields := []string{"id_front", "id_back", "selfie", "ownership_proof"}
	savedPaths := make(map[string]string)

	userDocDir := filepath.Join("storage", "user-documents", strconv.FormatInt(userID, 10))
	if err := os.MkdirAll(userDocDir, 0o700); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not prepare document storage"})
		return
	}

	for _, field := range docFields {
		fileHeader, err := c.FormFile(field)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("document '%s' is required", field)})
			return
		}

		if fileHeader.Size > maxDocumentSize {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("document '%s' exceeds 5 MB limit", field)})
			return
		}

		f, err := fileHeader.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("could not open '%s'", field)})
			return
		}

		fileBytes, err := io.ReadAll(io.LimitReader(f, maxDocumentSize+1))
		f.Close()
		if err != nil || len(fileBytes) > maxDocumentSize {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("document '%s' exceeds 5 MB limit", field)})
			return
		}

		_, ext, err := detectDocType(fileBytes)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("document '%s' must be jpg, png, or pdf only", field)})
			return
		}

		randomFilename := fmt.Sprintf("%s_%s%s", field, randomHex(16), ext)
		dest := filepath.Join(userDocDir, randomFilename)

		if err := os.WriteFile(dest, fileBytes, 0o600); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not save document"})
			return
		}

		// Save relative storage path (never public URL)
		savedPaths[field] = filepath.ToSlash(filepath.Join("storage", "user-documents", strconv.FormatInt(userID, 10), randomFilename))
	}

	req := &VerificationRequest{
		UserID:             userID,
		LegalName:          legalName,
		IDNumberHash:       hashIDNumber(idNumber),
		Phone:              phone,
		OwnershipProofType: proofType,
		IDPhotoFront:       savedPaths["id_front"],
		IDPhotoBack:        savedPaths["id_back"],
		SelfiePhoto:        savedPaths["selfie"],
		OwnershipProof:     savedPaths["ownership_proof"],
		Status:             StatusPendingReview,
	}

	if err := h.repo.Create(req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not save verification request"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "verification request submitted successfully. It will be reviewed by an administrator.",
		"request": req,
	})
}

func (h *Handler) GetStatus(c *gin.Context) {
	userID := c.GetInt64(middleware.ContextUserID)

	latest, err := h.repo.GetLatestByUserID(userID)
	if errors.Is(err, ErrVerificationNotFound) || latest == nil {
		c.JSON(http.StatusOK, LandlordVerificationStatus{
			Status:    StatusUnverified,
			CanSubmit: true,
		})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load verification status"})
		return
	}

	canSubmit := (latest.Status == StatusRejected || latest.Status == StatusUnverified)

	c.JSON(http.StatusOK, LandlordVerificationStatus{
		Status:          latest.Status,
		Request:         latest,
		CanSubmit:       canSubmit,
		RejectionReason: latest.RejectionReason,
	})
}

func (h *Handler) AdminList(c *gin.Context) {
	status := c.Query("status")
	list, err := h.repo.List(status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load verification requests"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"verifications": list})
}

func (h *Handler) AdminGet(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid verification id"})
		return
	}

	vr, err := h.repo.FindByID(id)
	if errors.Is(err, ErrVerificationNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "verification request not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load verification request"})
		return
	}

	c.JSON(http.StatusOK, vr)
}

func (h *Handler) AdminServeDocument(c *gin.Context) {
	adminID := c.GetInt64(middleware.ContextUserID)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid verification id"})
		return
	}

	docType := strings.ToLower(strings.TrimSpace(c.Param("docType")))

	vr, err := h.repo.FindByID(id)
	if errors.Is(err, ErrVerificationNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "verification request not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load verification request"})
		return
	}

	var relPath string
	switch docType {
	case "id_front", "front":
		relPath = vr.IDPhotoFront
	case "id_back", "back":
		relPath = vr.IDPhotoBack
	case "selfie":
		relPath = vr.SelfiePhoto
	case "ownership_proof", "ownership", "proof":
		relPath = vr.OwnershipProof
	default:
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid document type. Allowed: id_front, id_back, selfie, ownership_proof"})
		return
	}

	if relPath == "" {
		c.JSON(http.StatusNotFound, gin.H{"message": "document path not found"})
		return
	}

	cleanPath := filepath.Clean(relPath)
	baseDir := filepath.Clean(filepath.Join("storage", "user-documents"))
	if !strings.HasPrefix(cleanPath, baseDir+string(filepath.Separator)) {
		c.JSON(http.StatusForbidden, gin.H{"message": "invalid document path"})
		return
	}

	// Verify file exists
	if _, err := os.Stat(cleanPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"message": "document file does not exist on disk"})
		return
	}

	// Audit log document access
	_ = h.repo.LogAudit(adminID, "VIEW_VERIFICATION_DOCUMENT", "verification", id, "Viewed "+docType+" document")

	c.File(cleanPath)
}

func (h *Handler) AdminReview(c *gin.Context) {
	adminID := c.GetInt64(middleware.ContextUserID)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid verification id"})
		return
	}

	var req ReviewVerificationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid request body"})
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))

	switch action {
	case "approve":
		if !req.ChecklistIDMatch || !req.ChecklistSelfieMatch || !req.ChecklistOwnershipMatch || !req.ChecklistPhoneConfirmed {
			c.JSON(http.StatusBadRequest, gin.H{"message": "all four verification checklist items must be confirmed before approval"})
			return
		}
		if err := h.repo.Approve(id, adminID, req); err != nil {
			if errors.Is(err, ErrVerificationNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"message": "verification request not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not approve verification"})
			return
		}
		_ = h.repo.LogAudit(adminID, "APPROVE_VERIFICATION", "verification", id, "Landlord verified and granted Verified badge")
		c.JSON(http.StatusOK, gin.H{"message": "landlord verification approved successfully"})

	case "reject":
		reason := strings.TrimSpace(req.RejectionReason)
		if reason == "" {
			c.JSON(http.StatusBadRequest, gin.H{"message": "rejection reason is required"})
			return
		}
		if err := h.repo.Reject(id, adminID, reason, req); err != nil {
			if errors.Is(err, ErrVerificationNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"message": "verification request not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not reject verification"})
			return
		}
		_ = h.repo.LogAudit(adminID, "REJECT_VERIFICATION", "verification", id, "Reason: "+reason)
		c.JSON(http.StatusOK, gin.H{"message": "landlord verification rejected"})

	case "revoke":
		if err := h.repo.Revoke(id, adminID); err != nil {
			if errors.Is(err, ErrVerificationNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"message": "verification request not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not revoke verification"})
			return
		}
		_ = h.repo.LogAudit(adminID, "REVOKE_VERIFICATION", "verification", id, "Verification revoked; all listings returned to pending")
		c.JSON(http.StatusOK, gin.H{"message": "landlord verification revoked; all listings returned to pending"})

	default:
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid action. Must be one of: approve, reject, revoke"})
	}
}
