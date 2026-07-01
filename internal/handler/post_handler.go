package handler

import (
	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/middleware"
	"github.com/WindyRivers/content-hub-go/internal/service"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
)

// PostHandler exposes content endpoints.
type PostHandler struct {
	svc *service.PostService
}

func NewPostHandler(svc *service.PostService) *PostHandler {
	return &PostHandler{svc: svc}
}

// Create godoc
// @Summary      Publish a new post
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body dto.CreatePostRequest true "post payload"
// @Success      201 {object} response.Envelope{data=dto.PostResponse}
// @Failure      400 {object} response.Envelope
// @Router       /posts [post]
func (h *PostHandler) Create(c *gin.Context) {
	var req dto.CreatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	uid := middleware.CurrentUserID(c)
	p, err := h.svc.Create(c.Request.Context(), uid, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	// Return the full detail (with author + zeroed live counts).
	detail, err := h.svc.GetDetail(c.Request.Context(), p.ID, uid)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, detail)
}

// Update godoc
// @Summary      Edit one of your posts
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "post id"
// @Param        body body dto.UpdatePostRequest true "fields to update"
// @Success      200 {object} response.Envelope{data=dto.PostResponse}
// @Failure      403 {object} response.Envelope
// @Failure      404 {object} response.Envelope
// @Router       /posts/{id} [patch]
func (h *PostHandler) Update(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	var req dto.UpdatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	uid := middleware.CurrentUserID(c)
	if _, err := h.svc.Update(c.Request.Context(), uid, id, req); err != nil {
		response.Error(c, err)
		return
	}
	detail, err := h.svc.GetDetail(c.Request.Context(), id, uid)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, detail)
}

// Delete godoc
// @Summary      Delete one of your posts
// @Tags         posts
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "post id"
// @Success      200 {object} response.Envelope
// @Failure      403 {object} response.Envelope
// @Router       /posts/{id} [delete]
func (h *PostHandler) Delete(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	uid := middleware.CurrentUserID(c)
	if err := h.svc.Delete(c.Request.Context(), uid, id); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// Detail godoc
// @Summary      Get a post's detail (cache-aside, live counts)
// @Tags         posts
// @Produce      json
// @Param        id path int true "post id"
// @Success      200 {object} response.Envelope{data=dto.PostResponse}
// @Failure      404 {object} response.Envelope
// @Router       /posts/{id} [get]
func (h *PostHandler) Detail(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	viewerID := middleware.CurrentUserID(c) // 0 if anonymous
	detail, err := h.svc.GetDetail(c.Request.Context(), id, viewerID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, detail)
}

// GlobalFeed godoc
// @Summary      Global latest feed (cursor paginated)
// @Tags         posts
// @Produce      json
// @Param        cursor query string false "opaque cursor from the previous page"
// @Param        limit query int false "page size (default 20, max 100)"
// @Success      200 {object} response.Envelope{data=dto.CursorPage[dto.PostResponse]}
// @Router       /posts [get]
func (h *PostHandler) GlobalFeed(c *gin.Context) {
	viewerID := middleware.CurrentUserID(c)
	page, err := h.svc.GlobalFeed(c.Request.Context(), c.Query("cursor"), queryLimit(c), viewerID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, page)
}

// FollowingFeed godoc
// @Summary      Feed of posts from users you follow (cursor paginated)
// @Tags         posts
// @Produce      json
// @Security     BearerAuth
// @Param        cursor query string false "opaque cursor from the previous page"
// @Param        limit query int false "page size (default 20, max 100)"
// @Success      200 {object} response.Envelope{data=dto.CursorPage[dto.PostResponse]}
// @Router       /posts/following [get]
func (h *PostHandler) FollowingFeed(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	page, err := h.svc.FollowingFeed(c.Request.Context(), uid, c.Query("cursor"), queryLimit(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, page)
}
