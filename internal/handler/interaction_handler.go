package handler

import (
	"github.com/WindyRivers/content-hub-go/internal/dto"
	"github.com/WindyRivers/content-hub-go/internal/middleware"
	"github.com/WindyRivers/content-hub-go/internal/service"
	"github.com/WindyRivers/content-hub-go/pkg/response"
	"github.com/gin-gonic/gin"
)

// InteractionHandler exposes like and comment endpoints.
type InteractionHandler struct {
	svc *service.InteractionService
}

func NewInteractionHandler(svc *service.InteractionService) *InteractionHandler {
	return &InteractionHandler{svc: svc}
}

// Like godoc
// @Summary      Like a post (idempotent)
// @Tags         interactions
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "post id"
// @Success      200 {object} response.Envelope
// @Failure      404 {object} response.Envelope
// @Router       /posts/{id}/like [post]
func (h *InteractionHandler) Like(c *gin.Context) {
	postID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	uid := middleware.CurrentUserID(c)
	count, err := h.svc.Like(c.Request.Context(), uid, postID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, gin.H{"liked": true, "like_count": count})
}

// Unlike godoc
// @Summary      Remove your like from a post (idempotent)
// @Tags         interactions
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "post id"
// @Success      200 {object} response.Envelope
// @Router       /posts/{id}/like [delete]
func (h *InteractionHandler) Unlike(c *gin.Context) {
	postID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	uid := middleware.CurrentUserID(c)
	count, err := h.svc.Unlike(c.Request.Context(), uid, postID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, gin.H{"liked": false, "like_count": count})
}

// CreateComment godoc
// @Summary      Comment on a post or reply to a comment (two levels)
// @Tags         interactions
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "post id"
// @Param        body body dto.CreateCommentRequest true "comment payload"
// @Success      201 {object} response.Envelope{data=dto.CommentResponse}
// @Failure      400 {object} response.Envelope
// @Failure      404 {object} response.Envelope
// @Router       /posts/{id}/comments [post]
func (h *InteractionHandler) CreateComment(c *gin.Context) {
	postID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	var req dto.CreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, response.CodeValidation, validationMessage(err))
		return
	}
	uid := middleware.CurrentUserID(c)
	comment, err := h.svc.Comment(c.Request.Context(), uid, postID, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, comment)
}

// ListComments godoc
// @Summary      List a post's comments with replies (cursor paginated)
// @Tags         interactions
// @Produce      json
// @Param        id path int true "post id"
// @Param        cursor query string false "opaque cursor from the previous page"
// @Param        limit query int false "page size (default 20, max 100)"
// @Success      200 {object} response.Envelope{data=dto.CursorPage[dto.CommentResponse]}
// @Router       /posts/{id}/comments [get]
func (h *InteractionHandler) ListComments(c *gin.Context) {
	postID, err := parseUintParam(c, "id")
	if err != nil {
		response.Fail(c, response.CodeBadRequest, "invalid post id")
		return
	}
	page, err := h.svc.ListComments(c.Request.Context(), postID, c.Query("cursor"), queryLimit(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, page)
}
