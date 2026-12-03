-- 008_landlord_verification_and_images.sql

ALTER TABLE users ADD COLUMN verification_status TEXT NOT NULL DEFAULT 'unverified';
ALTER TABLE users ADD COLUMN phone TEXT DEFAULT '';
ALTER TABLE users ADD COLUMN id_number_hash TEXT DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_users_verification_status ON users(verification_status);

ALTER TABLE property_images ADD COLUMN is_cover INTEGER NOT NULL DEFAULT 0;
ALTER TABLE property_images ADD COLUMN display_order INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_property_images_display_order ON property_images(property_id, display_order);

CREATE TABLE IF NOT EXISTS admin_audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    admin_id INTEGER NOT NULL,
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id INTEGER NOT NULL,
    details TEXT NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    FOREIGN KEY (admin_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_admin ON admin_audit_logs(admin_id);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON admin_audit_logs(action);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON admin_audit_logs(created_at);

CREATE TABLE IF NOT EXISTS verification_requests (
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
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,

    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (reviewed_by) REFERENCES users(id)
);

CREATE INDEX IF NOT EXISTS idx_verification_requests_user ON verification_requests(user_id);
CREATE INDEX IF NOT EXISTS idx_verification_requests_status ON verification_requests(status);
