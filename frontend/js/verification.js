// frontend/js/verification.js - Landlord verification & admin review helpers

async function getVerificationStatus() {
  return apiRequest("/verification/status");
}

async function submitVerification(formData) {
  return apiRequest("/verification", {
    method: "POST",
    body: formData,
    headers: {}
  });
}

async function adminListVerifications(status = "") {
  const qs = status && status !== "all" ? `?status=${encodeURIComponent(status)}` : "";
  const data = await apiRequest(`/admin/verifications${qs}`);
  return data.verifications || [];
}

async function adminGetVerification(id) {
  return apiRequest(`/admin/verifications/${id}`);
}

async function adminReviewVerification(id, payload) {
  return apiRequest(`/admin/verifications/${id}/review`, {
    method: "PATCH",
    body: JSON.stringify(payload)
  });
}

async function adminFetchVerificationDocument(id, docType) {
  const token = localStorage.getItem("token");
  const headers = token ? { Authorization: `Bearer ${token}` } : {};
  const response = await fetch(`${API_BASE_URL}/admin/verifications/${id}/document/${encodeURIComponent(docType)}`, {
    headers
  });

  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    throw new Error(data.message || "Could not load document");
  }

  const blob = await response.blob();
  const contentType = response.headers.get("Content-Type") || blob.type || "";
  return {
    url: URL.createObjectURL(blob),
    contentType
  };
}
