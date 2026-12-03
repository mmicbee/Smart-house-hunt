package properties

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-house-hunt/middleware"
)

type Handler struct {
	repo *Repository
}

func NewHandler(repo *Repository) *Handler {
	return &Handler{repo: repo}
}

func (h *Handler) Create(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)

	var req PropertyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid request body"})
		return
	}

	if msg := validateRequest(&req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": msg})
		return
	}

	status := "pending"
	if verified, err := h.repo.IsLandlordVerified(landlordID); err == nil && verified {
		status = "approved"
	}

	property := &Property{
		LandlordID:   landlordID,
		Title:        req.Title,
		Description:  req.Description,
		Location:     req.Location,
		Price:        req.Price,
		Bedrooms:     req.Bedrooms,
		Bathrooms:    req.Bathrooms,
		Amenities:    req.Amenities,
		PropertyType: req.PropertyType,
		Status:       status,
		Availability: "available",
	}

	if err := h.repo.Create(property); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not create property"})
		return
	}

	c.JSON(http.StatusCreated, toResponse(property))
}

func (h *Handler) Update(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}

	property, err := h.repo.FindByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if property.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only edit your own listings"})
		return
	}

	var req PropertyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid request body"})
		return
	}

	if msg := validateRequest(&req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": msg})
		return
	}

	property.Title = req.Title
	property.Description = req.Description
	property.Location = req.Location
	property.Price = req.Price
	property.Bedrooms = req.Bedrooms
	property.Bathrooms = req.Bathrooms
	property.Amenities = req.Amenities
	if req.PropertyType != "" {
		property.PropertyType = strings.ToLower(strings.TrimSpace(req.PropertyType))
	}

	if err := h.repo.Update(property); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not update property"})
		return
	}

	c.JSON(http.StatusOK, toResponse(property))
}

func (h *Handler) Delete(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}

	property, err := h.repo.FindByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if property.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only delete your own listings"})
		return
	}

	if err := h.repo.Delete(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not delete property"})
		return
	}

	_ = os.RemoveAll(filepath.Join("storage", "property-images", strconv.FormatInt(id, 10)))

	c.JSON(http.StatusOK, gin.H{"message": "property deleted"})
}

const (
	maxImageSize           = 5 << 20 // 5 MB
	defaultPlaceholderPath = "uploads/property-images/placeholders/default-house.svg"
)

func placeholderForType(propertyType string) string {
	switch strings.ToLower(strings.TrimSpace(propertyType)) {
	case "bedsitter":
		return "uploads/property-images/placeholders/bedsitter.svg"
	case "studio":
		return "uploads/property-images/placeholders/studio.svg"
	case "house":
		return "uploads/property-images/placeholders/house.svg"
	case "apartment":
		return "uploads/property-images/placeholders/apartment.svg"
	default:
		return defaultPlaceholderPath
	}
}

func ensureImagesFallback(images []PropertyImage, propertyType ...string) []PropertyImage {
	if len(images) > 0 {
		return images
	}
	path := defaultPlaceholderPath
	if len(propertyType) > 0 {
		path = placeholderForType(propertyType[0])
	}
	return []PropertyImage{
		{
			ID:           0,
			FilePath:     path,
			IsCover:      true,
			DisplayOrder: 1,
		},
	}
}

func (h *Handler) UploadImage(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}

	property, err := h.repo.FindByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if property.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only add images to your own listings"})
		return
	}

	currentCount, err := h.repo.CountImages(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not check current image count"})
		return
	}

	// Support both multi-file ("images") and single-file ("image")
	form, formErr := c.MultipartForm()
	var files []*multipart.FileHeader
	if formErr == nil && form != nil {
		files = form.File["images"]
		if len(files) == 0 {
			files = form.File["image"]
		}
	} else {
		_, header, fileErr := c.Request.FormFile("image")
		if fileErr == nil && header != nil {
			files = []*multipart.FileHeader{header}
		}
	}

	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "an image file is required"})
		return
	}

	if currentCount+len(files) > 10 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "maximum 10 photos allowed per listing"})
		return
	}

	type preparedImage struct {
		ext        string
		cleanBytes []byte
	}
	prepared := make([]preparedImage, 0, len(files))

	for _, fh := range files {
		if fh.Size > maxImageSize {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("file %s exceeds maximum 5 MB limit", fh.Filename)})
			return
		}

		f, err := fh.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": "could not read uploaded file"})
			return
		}

		fileBytes, err := io.ReadAll(io.LimitReader(f, maxImageSize+1))
		f.Close()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not read file bytes"})
			return
		}

		if len(fileBytes) > maxImageSize {
			c.JSON(http.StatusBadRequest, gin.H{"message": fmt.Sprintf("file %s exceeds maximum 5 MB limit", fh.Filename)})
			return
		}

		mimeType, ext, err := detectImageType(fileBytes)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": "only jpg, png, or webp images are supported"})
			return
		}

		cleanBytes, err := StripEXIF(fileBytes, mimeType)
		if err != nil {
			cleanBytes = fileBytes
		}
		prepared = append(prepared, preparedImage{ext: ext, cleanBytes: cleanBytes})
	}

	if currentCount+len(files) < 3 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "minimum 3 photos are required per listing"})
		return
	}

	dir := filepath.Join("storage", "property-images", strconv.FormatInt(id, 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not create image directory"})
		return
	}

	var addedImages []PropertyImage

	for _, item := range prepared {
		randomFilename := fmt.Sprintf("%s%s", randomHex(16), item.ext)
		dest := filepath.Join(dir, randomFilename)

		if err := os.WriteFile(dest, item.cleanBytes, 0o644); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not save image"})
			return
		}

		image := &PropertyImage{
			PropertyID: id,
			FilePath: filepath.ToSlash(filepath.Join(
				"uploads", "property-images", strconv.FormatInt(id, 10), randomFilename,
			)),
		}
		if err := h.repo.AddImage(image); err != nil {
			_ = os.Remove(dest)
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not record image"})
			return
		}
		addedImages = append(addedImages, *image)
	}

	if len(addedImages) == 1 {
		c.JSON(http.StatusCreated, addedImages[0])
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "images uploaded successfully",
		"images":  addedImages,
	})
}

func (h *Handler) SetCoverImage(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)
	propID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}
	imageID, err := strconv.ParseInt(c.Param("imageId"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid image id"})
		return
	}

	prop, err := h.repo.FindByID(propID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if prop.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only manage images on your own listings"})
		return
	}

	if err := h.repo.SetCoverImage(propID, imageID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"message": "image not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not set cover image"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "cover image updated successfully"})
}

func (h *Handler) ReorderImages(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)
	propID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}

	prop, err := h.repo.FindByID(propID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if prop.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only manage images on your own listings"})
		return
	}

	var req ReorderImagesRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.ImageIDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"message": "valid image_ids array is required"})
		return
	}

	if err := h.repo.ReorderImages(propID, req.ImageIDs); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not reorder images"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "images reordered successfully"})
}

func (h *Handler) DeleteImage(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)
	propID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}
	imageID, err := strconv.ParseInt(c.Param("imageId"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid image id"})
		return
	}

	prop, err := h.repo.FindByID(propID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}
	if prop.LandlordID != landlordID {
		c.JSON(http.StatusForbidden, gin.H{"message": "you can only delete images from your own listings"})
		return
	}

	filePath, err := h.repo.DeleteImage(propID, imageID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"message": "image not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not delete image"})
		return
	}

	diskPath := filepath.Join("storage", strings.TrimPrefix(filePath, "uploads/"))
	_ = os.Remove(diskPath)

	c.JSON(http.StatusOK, gin.H{"message": "image deleted successfully"})
}

func (h *Handler) Mine(c *gin.Context) {
	landlordID := c.GetInt64(middleware.ContextUserID)

	list, err := h.repo.ListByLandlord(landlordID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load listings"})
		return
	}

	landlordName, isVerified, _ := h.repo.GetLandlordInfo(landlordID)

	items := make([]PropertyListItem, 0, len(list))
	for _, property := range list {
		images, err := h.repo.ListImagesByProperty(property.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load listing images"})
			return
		}
		items = append(items, PropertyListItem{
			Property:         property,
			Images:           ensureImagesFallback(images, property.PropertyType),
			LandlordVerified: isVerified,
			LandlordName:     landlordName,
		})
	}

	c.JSON(http.StatusOK, gin.H{"properties": items})
}

func (h *Handler) ListApproved(c *gin.Context) {
	var filters FilterParams
	hasFilter := false

	if loc := strings.TrimSpace(c.Query("location")); loc != "" {
		filters.Location = loc
		hasFilter = true
	}

	if pt := strings.TrimSpace(c.Query("property_type")); pt != "" {
		filters.PropertyType = pt
		hasFilter = true
	} else if pt := strings.TrimSpace(c.Query("type")); pt != "" {
		filters.PropertyType = pt
		hasFilter = true
	}

	if minPriceStr := strings.TrimSpace(c.Query("min_price")); minPriceStr != "" {
		val, err := strconv.ParseInt(minPriceStr, 10, 64)
		if err != nil || val < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"message": "invalid min_price parameter"})
			return
		}
		filters.MinPrice = &val
		hasFilter = true
	}

	if maxPriceStr := strings.TrimSpace(c.Query("max_price")); maxPriceStr != "" {
		val, err := strconv.ParseInt(maxPriceStr, 10, 64)
		if err != nil || val < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"message": "invalid max_price parameter"})
			return
		}
		filters.MaxPrice = &val
		hasFilter = true
	}

	if filters.MinPrice != nil && filters.MaxPrice != nil && *filters.MinPrice > *filters.MaxPrice {
		c.JSON(http.StatusBadRequest, gin.H{"message": "min_price cannot be greater than max_price"})
		return
	}

	if bedsStr := strings.TrimSpace(c.Query("bedrooms")); bedsStr != "" {
		if strings.HasSuffix(bedsStr, "+") {
			val, err := strconv.Atoi(strings.TrimSuffix(bedsStr, "+"))
			if err != nil || val < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"message": "invalid bedrooms parameter"})
				return
			}
			filters.MinBedrooms = &val
			hasFilter = true
		} else {
			val, err := strconv.Atoi(bedsStr)
			if err != nil || val < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"message": "invalid bedrooms parameter"})
				return
			}
			filters.Bedrooms = &val
			hasFilter = true
		}
	}

	if bathsStr := strings.TrimSpace(c.Query("bathrooms")); bathsStr != "" {
		val, err := strconv.Atoi(bathsStr)
		if err != nil || val < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"message": "invalid bathrooms parameter"})
			return
		}
		filters.Bathrooms = &val
		hasFilter = true
	}

	amenities := strings.TrimSpace(c.Query("amenities"))
	if amenities == "" {
		amenities = strings.TrimSpace(c.Query("amenity"))
	}
	if amenities != "" {
		filters.Amenities = amenities
		hasFilter = true
	}

	var list []Property
	var err error
	if hasFilter {
		list, err = h.repo.ListApproved(filters)
	} else {
		list, err = h.repo.ListApproved()
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load properties"})
		return
	}

	items := make([]PropertyListItem, 0, len(list))
	for _, property := range list {
		images, err := h.repo.ListImagesByProperty(property.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property images"})
			return
		}
		landlordName, isVerified, _ := h.repo.GetLandlordInfo(property.LandlordID)
		items = append(items, PropertyListItem{
			Property:         property,
			Images:           ensureImagesFallback(images, property.PropertyType),
			LandlordVerified: isVerified,
			LandlordName:     landlordName,
		})
	}

	c.JSON(http.StatusOK, gin.H{"properties": items})
}

func (h *Handler) GetApproved(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "invalid property id"})
		return
	}

	property, err := h.repo.FindByID(id)
	if errors.Is(err, sql.ErrNoRows) || (property != nil && property.Status != "approved") {
		c.JSON(http.StatusNotFound, gin.H{"message": "property not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property"})
		return
	}

	images, err := h.repo.ListImagesByProperty(property.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "could not load property images"})
		return
	}

	landlordName, isVerified, _ := h.repo.GetLandlordInfo(property.LandlordID)

	c.JSON(http.StatusOK, PropertyListItem{
		Property:         *property,
		Images:           ensureImagesFallback(images, property.PropertyType),
		LandlordVerified: isVerified,
		LandlordName:     landlordName,
	})
}

func validateRequest(req *PropertyRequest) string {
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	req.Location = strings.TrimSpace(req.Location)
	req.Amenities = strings.TrimSpace(req.Amenities)

	switch {
	case req.Title == "":
		return "title is required"
	case req.Description == "":
		return "description is required"
	case req.Location == "":
		return "location is required"
	case req.Price <= 0:
		return "price must be greater than zero"
	case req.Bedrooms < 0:
		return "bedrooms cannot be negative"
	case req.Bathrooms < 0:
		return "bathrooms cannot be negative"
	}

	return ""
}