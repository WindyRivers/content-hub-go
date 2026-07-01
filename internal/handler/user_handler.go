package handler

import (
	"strconv"

	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/middleware"
	"github.com/WindyRivers/content-hub-go/internal/service"
	"github.com/WindyRivers/content-hub-go/pkg/jwt"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
)

// UserHandler exposes the user, auth and follow endpoints. Handlers stay thin:
// they bind+validate input, call the service, and render the response — no
// business logic or SQL lives here.
type UserHandler struct {
	svc *service.UserService
}

func NewUserHandler(svc *service.UserService) *UserHandler {
	return &UserHandler{svc: svc}
}

// Register godoc
// @Summary      Register a new account
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        body body dto.RegisterRequest true "registration payload"
// @Success      201 {object} response.Envelope{data=dto.UserResponse}
// @Failure      400 {object} response.Envelope
// @Failure      409 {object} response.Envelope
// @Router       /auth/register [post]
func (h *UserHandler) Register(c *gin.Context) {
	var req dto.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	u, err := h.svc.Register(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, dto.NewUserResponse(u))
}

// Login godoc
// @Summary      Log in and receive a JWT token pair
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        body body dto.LoginRequest true "login payload"
// @Success      200 {object} response.Envelope{data=jwt.TokenPair}
// @Failure      400 {object} response.Envelope
// @Failure      401 {object} response.Envelope
// @Router       /auth/login [post]
func (h *UserHandler) Login(c *gin.Context) {
	var req dto.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	pair, _, err := h.svc.Login(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, pair)
}

// Refresh godoc
// @Summary      Exchange a refresh token for a new token pair
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        body body dto.RefreshRequest true "refresh payload"
// @Success      200 {object} response.Envelope{data=jwt.TokenPair}
// @Failure      401 {object} response.Envelope
// @Router       /auth/refresh [post]
func (h *UserHandler) Refresh(c *gin.Context) {
	var req dto.RefreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	pair, err := h.svc.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, pair)
}

// Me godoc
// @Summary      Get the current authenticated user
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} response.Envelope{data=dto.UserResponse}
// @Failure      401 {object} response.Envelope
// @Router       /users/me [get]
func (h *UserHandler) Me(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	u, err := h.svc.GetByID(c.Request.Context(), uid)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, dto.NewUserResponse(u))
}

// UpdateProfile godoc
// @Summary      Update the current user's profile
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body dto.UpdateProfileRequest true "profile fields"
// @Success      200 {object} response.Envelope{data=dto.UserResponse}
// @Router       /users/me [patch]
func (h *UserHandler) UpdateProfile(c *gin.Context) {
	var req dto.UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	uid := middleware.CurrentUserID(c)
	u, err := h.svc.UpdateProfile(c.Request.Context(), uid, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, dto.NewUserResponse(u))
}

// GetUser godoc
// @Summary      Get a user's public profile by id
// @Tags         users
// @Produce      json
// @Param        id path int true "user id"
// @Success      200 {object} response.Envelope{data=dto.UserResponse}
// @Failure      404 {object} response.Envelope
// @Router       /users/{id} [get]
func (h *UserHandler) GetUser(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid user id")
		return
	}
	u, err := h.svc.GetByID(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, dto.NewUserResponse(u))
}

// Follow godoc
// @Summary      Follow a user
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "user id to follow"
// @Success      200 {object} response.Envelope
// @Failure      400 {object} response.Envelope
// @Failure      404 {object} response.Envelope
// @Router       /users/{id}/follow [post]
func (h *UserHandler) Follow(c *gin.Context) {
	targetID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid user id")
		return
	}
	uid := middleware.CurrentUserID(c)
	if err := h.svc.Follow(c.Request.Context(), uid, targetID); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, gin.H{"following": true})
}

// Unfollow godoc
// @Summary      Unfollow a user
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "user id to unfollow"
// @Success      200 {object} response.Envelope
// @Router       /users/{id}/follow [delete]
func (h *UserHandler) Unfollow(c *gin.Context) {
	targetID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid user id")
		return
	}
	uid := middleware.CurrentUserID(c)
	if err := h.svc.Unfollow(c.Request.Context(), uid, targetID); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, gin.H{"following": false})
}

// ensure the jwt package is referenced for swagger model generation.
var _ = jwt.TokenPair{}

func parseUintParam(c *gin.Context, name string) (uint, error) {
	raw := c.Param(name)
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(n), nil
}
