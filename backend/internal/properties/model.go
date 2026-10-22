package properties

import "time"

type Property struct {
	ID              int64     `json:"id"`
	LandlordID      int64     `json:"landlord_id"`
	Title           string    `json:"title"`
	Description     string    `json:"description"`
	Location        string    `json:"location"`
	Price           int64     `json:"price"`
	Bedrooms        int       `json:"bedrooms"`
	Bathrooms       int       `json:"bathrooms"`
	Amenities       string    `json:"amenities"`
	PropertyType    string    `json:"property_type"`
	Status          string    `json:"status"`
	Availability    string    `json:"availability"`
	RejectionReason string    `json:"rejection_reason,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type PropertyImage struct {
	ID           int64     `json:"id"`
	PropertyID   int64     `json:"property_id"`
	FilePath     string    `json:"file_path"`
	IsCover      bool      `json:"is_cover"`
	DisplayOrder int       `json:"display_order"`
	CreatedAt    time.Time `json:"created_at"`
}
