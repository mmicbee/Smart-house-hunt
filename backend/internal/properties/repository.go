package properties

import (
	"database/sql"
	"strings"
)

type Repository struct {
	db *sql.DB
}

const propertyColumns = "id, landlord_id, title, description, location, price, bedrooms, bathrooms, amenities, property_type, status, created_at, updated_at"

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(property *Property) error {
	if property.PropertyType == "" {
		property.PropertyType = detectPropertyType(property.Title, property.Bedrooms)
	}
	query := `
		INSERT INTO properties (landlord_id, title, description, location, price, bedrooms, bathrooms, amenities, property_type, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id, status, created_at, updated_at
	`

	return r.db.QueryRow(
		query,
		property.LandlordID,
		property.Title,
		property.Description,
		property.Location,
		property.Price,
		property.Bedrooms,
		property.Bathrooms,
		property.Amenities,
		property.PropertyType,
		property.Status,
	).Scan(
		&property.ID,
		&property.Status,
		&property.CreatedAt,
		&property.UpdatedAt,
	)
}

func (r *Repository) FindByID(id int64) (*Property, error) {
	query := `
		SELECT ` + propertyColumns + `
		FROM properties
		WHERE id = ?
	`

	property := &Property{}
	err := r.db.QueryRow(query, id).Scan(
		&property.ID,
		&property.LandlordID,
		&property.Title,
		&property.Description,
		&property.Location,
		&property.Price,
		&property.Bedrooms,
		&property.Bathrooms,
		&property.Amenities,
		&property.PropertyType,
		&property.Status,
		&property.CreatedAt,
		&property.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return property, nil
}

func (r *Repository) ListByLandlord(landlordID int64) ([]Property, error) {
	rows, err := r.db.Query(`
		SELECT `+propertyColumns+`
		FROM properties
		WHERE landlord_id = ?
		ORDER BY id DESC
	`, landlordID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Property, 0)
	for rows.Next() {
		var property Property
		if err := rows.Scan(
			&property.ID,
			&property.LandlordID,
			&property.Title,
			&property.Description,
			&property.Location,
			&property.Price,
			&property.Bedrooms,
			&property.Bathrooms,
			&property.Amenities,
			&property.PropertyType,
			&property.Status,
			&property.CreatedAt,
			&property.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, property)
	}

	return list, rows.Err()
}

func (r *Repository) ListApproved(filters ...FilterParams) ([]Property, error) {
	query := `SELECT ` + propertyColumns + ` FROM properties WHERE status = 'approved'`
	var args []any

	if len(filters) > 0 {
		f := filters[0]
		if loc := strings.TrimSpace(f.Location); loc != "" {
			query += " AND LOWER(location) LIKE ?"
			args = append(args, "%"+strings.ToLower(loc)+"%")
		}
		if pt := strings.TrimSpace(f.PropertyType); pt != "" {
			query += " AND LOWER(property_type) = ?"
			args = append(args, strings.ToLower(pt))
		}
		if f.MinPrice != nil {
			query += " AND price >= ?"
			args = append(args, *f.MinPrice)
		}
		if f.MaxPrice != nil {
			query += " AND price <= ?"
			args = append(args, *f.MaxPrice)
		}
		if f.MinBedrooms != nil {
			query += " AND bedrooms >= ?"
			args = append(args, *f.MinBedrooms)
		} else if f.Bedrooms != nil {
			query += " AND bedrooms = ?"
			args = append(args, *f.Bedrooms)
		}
		if f.Bathrooms != nil {
			query += " AND bathrooms = ?"
			args = append(args, *f.Bathrooms)
		}
		if am := strings.TrimSpace(f.Amenities); am != "" {
			for _, item := range strings.Split(am, ",") {
				item = strings.TrimSpace(item)
				if item != "" {
					query += " AND LOWER(amenities) LIKE ?"
					args = append(args, "%"+strings.ToLower(item)+"%")
				}
			}
		}
	}

	query += " ORDER BY id DESC"

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Property, 0)
	for rows.Next() {
		var property Property
		if err := rows.Scan(
			&property.ID,
			&property.LandlordID,
			&property.Title,
			&property.Description,
			&property.Location,
			&property.Price,
			&property.Bedrooms,
			&property.Bathrooms,
			&property.Amenities,
			&property.PropertyType,
			&property.Status,
			&property.CreatedAt,
			&property.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, property)
	}

	return list, rows.Err()
}

func (r *Repository) ListImagesByProperty(propertyID int64) ([]PropertyImage, error) {
	rows, err := r.db.Query(`
		SELECT id, property_id, file_path, COALESCE(is_cover, 0), COALESCE(display_order, 0), created_at
		FROM property_images
		WHERE property_id = ?
		ORDER BY is_cover DESC, display_order ASC, id ASC
	`, propertyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]PropertyImage, 0)
	for rows.Next() {
		var image PropertyImage
		var isCoverInt int
		if err := rows.Scan(&image.ID, &image.PropertyID, &image.FilePath, &isCoverInt, &image.DisplayOrder, &image.CreatedAt); err != nil {
			return nil, err
		}
		image.IsCover = (isCoverInt == 1)
		list = append(list, image)
	}

	return list, rows.Err()
}

func (r *Repository) Update(property *Property) error {
	if property.PropertyType == "" {
		property.PropertyType = detectPropertyType(property.Title, property.Bedrooms)
	}
	query := `
		UPDATE properties
		SET title = ?, description = ?, location = ?, price = ?,
			bedrooms = ?, bathrooms = ?, amenities = ?, property_type = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
		RETURNING status, created_at, updated_at
	`

	return r.db.QueryRow(
		query,
		property.Title,
		property.Description,
		property.Location,
		property.Price,
		property.Bedrooms,
		property.Bathrooms,
		property.Amenities,
		property.PropertyType,
		property.ID,
	).Scan(
		&property.Status,
		&property.CreatedAt,
		&property.UpdatedAt,
	)
}

func (r *Repository) Delete(id int64) error {
	_, err := r.db.Exec("DELETE FROM properties WHERE id = ?", id)
	return err
}

func (r *Repository) AddImage(image *PropertyImage) error {
	var count int
	_ = r.db.QueryRow("SELECT COUNT(*) FROM property_images WHERE property_id = ?", image.PropertyID).Scan(&count)
	isCoverInt := 0
	if count == 0 || image.IsCover {
		isCoverInt = 1
		image.IsCover = true
	}
	if image.DisplayOrder == 0 {
		image.DisplayOrder = count + 1
	}

	query := `
		INSERT INTO property_images (property_id, file_path, is_cover, display_order)
		VALUES (?, ?, ?, ?)
		RETURNING id, is_cover, display_order, created_at
	`

	var returnedCover int
	err := r.db.QueryRow(query, image.PropertyID, image.FilePath, isCoverInt, image.DisplayOrder).Scan(
		&image.ID,
		&returnedCover,
		&image.DisplayOrder,
		&image.CreatedAt,
	)
	if err != nil {
		return err
	}
	image.IsCover = (returnedCover == 1)
	return nil
}

func (r *Repository) CountImages(propertyID int64) (int, error) {
	var count int
	err := r.db.QueryRow("SELECT COUNT(*) FROM property_images WHERE property_id = ?", propertyID).Scan(&count)
	return count, err
}

func (r *Repository) SetCoverImage(propertyID, imageID int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("UPDATE property_images SET is_cover = 0 WHERE property_id = ?", propertyID); err != nil {
		return err
	}
	res, err := tx.Exec("UPDATE property_images SET is_cover = 1 WHERE property_id = ? AND id = ?", propertyID, imageID)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (r *Repository) ReorderImages(propertyID int64, imageIDs []int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for order, id := range imageIDs {
		if _, err := tx.Exec("UPDATE property_images SET display_order = ? WHERE property_id = ? AND id = ?", order+1, propertyID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repository) DeleteImage(propertyID, imageID int64) (string, error) {
	var filePath string
	var isCover int
	err := r.db.QueryRow("SELECT file_path, COALESCE(is_cover, 0) FROM property_images WHERE property_id = ? AND id = ?", propertyID, imageID).Scan(&filePath, &isCover)
	if err != nil {
		return "", err
	}

	_, err = r.db.Exec("DELETE FROM property_images WHERE property_id = ? AND id = ?", propertyID, imageID)
	if err != nil {
		return "", err
	}

	if isCover == 1 {
		_, _ = r.db.Exec(`
			UPDATE property_images
			SET is_cover = 1
			WHERE id = (
				SELECT id FROM property_images
				WHERE property_id = ?
				ORDER BY display_order ASC, id ASC
				LIMIT 1
			)
		`, propertyID)
	}

	return filePath, nil
}

func (r *Repository) IsLandlordVerified(landlordID int64) (bool, error) {
	var count int
	err := r.db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ? AND verification_status = 'verified'", landlordID).Scan(&count)
	return count > 0, err
}

func (r *Repository) GetLandlordInfo(landlordID int64) (string, bool, error) {
	var name string
	var status string
	err := r.db.QueryRow("SELECT name, COALESCE(verification_status, 'unverified') FROM users WHERE id = ?", landlordID).Scan(&name, &status)
	if err != nil {
		return "", false, err
	}
	return name, status == "verified", nil
}

func (r *Repository) UpdateStatus(id int64, status string) (*Property, error) {
	query := `
		UPDATE properties
		SET status = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
		RETURNING ` + propertyColumns + `
	`

	p := &Property{}
	err := r.db.QueryRow(query, status, id).Scan(
		&p.ID,
		&p.LandlordID,
		&p.Title,
		&p.Description,
		&p.Location,
		&p.Price,
		&p.Bedrooms,
		&p.Bathrooms,
		&p.Amenities,
		&p.PropertyType,
		&p.Status,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return p, nil
}