// Package router wires middleware, handlers and route groups into a Gin engine.
// Keeping routing in one place makes the API surface easy to audit and shows at
// a glance which endpoints require authentication and which are rate limited.
package router

import (
	"github.com/WindyRivers/content-hub-go/internal/config"
	"github.com/WindyRivers/content-hub-go/internal/handler"
	"github.com/WindyRivers/content-hub-go/internal/middleware"
	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/ratelimit"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/WindyRivers/content-hub-go/docs" // generated swagger docs
)

// Handlers bundles every handler so the router constructor stays tidy.
type Handlers struct {
	User        *handler.UserHandler
	Post        *handler.PostHandler
	Interaction *handler.InteractionHandler
	Health      *handler.HealthHandler
}

// Deps carries the cross-cutting dependencies the router needs to build
// middleware (auth + the two rate limiters).
type Deps struct {
	Config       *config.Config
	JWT          *jwt.Manager
	LoginLimiter *ratelimit.Limiter
	PostLimiter  *ratelimit.Limiter
}

// New builds the fully wired Gin engine.
func New(h Handlers, d Deps) *gin.Engine {
	if d.Config.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(middleware.Recovery(), middleware.RequestID(), middleware.Logger())

	// Health probes live outside the versioned API.
	r.GET("/healthz", h.Health.Live)
	r.GET("/readyz", h.Health.Ready)

	// Swagger UI.
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	auth := middleware.Auth(d.JWT)
	optionalAuth := middleware.OptionalAuth(d.JWT)
	loginRL := middleware.RateLimit(d.LoginLimiter, "login", middleware.KeyByIP)
	postRL := middleware.RateLimit(d.PostLimiter, "post", middleware.KeyByUser)

	v1 := r.Group("/api/v1")
	{
		// Auth endpoints (public, login is rate limited to blunt brute force).
		authGroup := v1.Group("/auth")
		{
			authGroup.POST("/register", h.User.Register)
			authGroup.POST("/login", loginRL, h.User.Login)
			authGroup.POST("/refresh", h.User.Refresh)
		}

		// User endpoints.
		users := v1.Group("/users")
		{
			users.GET("/me", auth, h.User.Me)
			users.PATCH("/me", auth, h.User.UpdateProfile)
			users.GET("/:id", h.User.GetUser)
			users.POST("/:id/follow", auth, h.User.Follow)
			users.DELETE("/:id/follow", auth, h.User.Unfollow)
		}

		// Post endpoints. Reads use OptionalAuth so anonymous users can browse
		// while logged-in users get a personalised "liked" flag. Post creation
		// is rate limited per user.
		posts := v1.Group("/posts")
		{
			posts.GET("", optionalAuth, h.Post.GlobalFeed)
			posts.POST("", auth, postRL, h.Post.Create)
			posts.GET("/following", auth, h.Post.FollowingFeed)
			posts.GET("/:id", optionalAuth, h.Post.Detail)
			posts.PATCH("/:id", auth, h.Post.Update)
			posts.DELETE("/:id", auth, h.Post.Delete)

			// Interactions nested under a post.
			posts.POST("/:id/like", auth, h.Interaction.Like)
			posts.DELETE("/:id/like", auth, h.Interaction.Unlike)
			posts.GET("/:id/comments", h.Interaction.ListComments)
			posts.POST("/:id/comments", auth, h.Interaction.CreateComment)
		}
	}

	return r
}
