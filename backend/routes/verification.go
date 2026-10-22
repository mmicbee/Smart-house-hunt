package routes

import (
	"database/sql"

	"github.com/gin-gonic/gin"

	"smart-house-hunt/config"
	"smart-house-hunt/internal/verification"
	"smart-house-hunt/middleware"
)

func SetupVerificationRoutes(api *gin.RouterGroup, db *sql.DB, cfg *config.Config) {
	repo := verification.NewRepository(db)
	handler := verification.NewHandler(repo)

	// Landlord verification endpoints
	landlordGroup := api.Group("/verification",
		middleware.RequireAuth(cfg.JWTSecret),
		middleware.RequireRole("landlord"),
	)
	{
		landlordGroup.POST("", handler.Submit)
		landlordGroup.GET("", handler.GetStatus)
		landlordGroup.GET("/status", handler.GetStatus)
	}

	// Admin verification endpoints
	adminGroup := api.Group("/admin/verifications",
		middleware.RequireAuth(cfg.JWTSecret),
		middleware.RequireRole("admin"),
	)
	{
		adminGroup.GET("", handler.AdminList)
		adminGroup.GET("/:id", handler.AdminGet)
		adminGroup.GET("/:id/document/:docType", handler.AdminServeDocument)
		adminGroup.GET("/:id/documents/:docType", handler.AdminServeDocument)
		adminGroup.PATCH("/:id/review", handler.AdminReview)
		adminGroup.PUT("/:id/review", handler.AdminReview)
		adminGroup.POST("/:id/review", handler.AdminReview)
	}
}
