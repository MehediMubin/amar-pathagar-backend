package bookhandler

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yourusername/online-library/internal/book"
	"github.com/yourusername/online-library/internal/domain"
	"github.com/yourusername/online-library/internal/rest/middleware"
	"github.com/yourusername/online-library/internal/rest/response"
	"go.uber.org/zap"
)

type Handler struct {
	bookSvc book.Service
	log     *zap.Logger
}

func NewHandler(bookSvc book.Service, log *zap.Logger) *Handler {
	return &Handler{bookSvc: bookSvc, log: log}
}

type CreateBookRequest struct {
	Title          string   `json:"title" binding:"required"`
	Author         string   `json:"author" binding:"required"`
	ISBN           string   `json:"isbn"`
	CoverURL       string   `json:"cover_url"`
	Description    string   `json:"description"`
	Category       string   `json:"category"`
	Tags           []string `json:"tags"`
	Topics         []string `json:"topics"`
	PhysicalCode   string   `json:"physical_code"`
	MaxReadingDays int      `json:"max_reading_days"`
}

func (h *Handler) Create(c *gin.Context) {
	var req CreateBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	userID := middleware.GetUserID(c)

	// Default to 14 days if not provided
	maxReadingDays := req.MaxReadingDays
	if maxReadingDays <= 0 {
		maxReadingDays = 14
	}

	book := &domain.Book{
		Title:          req.Title,
		Author:         req.Author,
		ISBN:           req.ISBN,
		CoverURL:       req.CoverURL,
		Description:    req.Description,
		Category:       req.Category,
		Tags:           req.Tags,
		Topics:         req.Topics,
		PhysicalCode:   req.PhysicalCode,
		MaxReadingDays: maxReadingDays,
		CreatedBy:      &userID,
	}

	created, err := h.bookSvc.Create(c.Request.Context(), book)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, created)
}

func (h *Handler) GetByID(c *gin.Context) {
	id := c.Param("id")
	book, err := h.bookSvc.GetByID(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, book)
}

func (h *Handler) List(c *gin.Context) {
	search := c.Query("search")
	status := c.Query("status")
	
	// Parse pagination params
	page, limit, offset := response.ParsePaginationParams(c)

	var books []*domain.Book
	var total int64
	var err error

	if search != "" {
		books, total, err = h.bookSvc.Search(c.Request.Context(), search, limit, offset)
	} else if status != "" {
		books, total, err = h.bookSvc.List(c.Request.Context(), limit, offset)
		// Filter by status if provided
		if err == nil {
			filtered := []*domain.Book{}
			for _, book := range books {
				if string(book.Status) == status {
					filtered = append(filtered, book)
				}
			}
			books = filtered
			total = int64(len(books)) // Update total for filtered results
		}
	} else {
		books, total, err = h.bookSvc.List(c.Request.Context(), limit, offset)
	}

	if err != nil {
		response.Error(c, err)
		return
	}

	pagination := response.BuildPagination(total, page, limit)
	response.SuccessWithPagination(c, "books retrieved successfully", books, pagination)
}

func (h *Handler) Update(c *gin.Context) {
	id := c.Param("id")
	var req CreateBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	book := &domain.Book{
		Title:        req.Title,
		Author:       req.Author,
		ISBN:         req.ISBN,
		CoverURL:     req.CoverURL,
		Description:  req.Description,
		Category:     req.Category,
		Tags:         req.Tags,
		Topics:       req.Topics,
		PhysicalCode: req.PhysicalCode,
	}

	updated, err := h.bookSvc.Update(c.Request.Context(), id, book)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, updated)
}

func (h *Handler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.bookSvc.Delete(c.Request.Context(), id); err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"message": "book deleted"})
}

func (h *Handler) RequestBook(c *gin.Context) {
	id := c.Param("id")
	userID := middleware.GetUserID(c)

	request, err := h.bookSvc.RequestBook(c.Request.Context(), id, userID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, request)
}

func (h *Handler) GetUserRequests(c *gin.Context) {
	userID := middleware.GetUserID(c)

	requests, err := h.bookSvc.GetUserRequests(c.Request.Context(), userID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, requests)
}

func (h *Handler) CheckBookRequested(c *gin.Context) {
	id := c.Param("id")
	userID := middleware.GetUserID(c)

	requested, err := h.bookSvc.CheckBookRequested(c.Request.Context(), id, userID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, gin.H{"requested": requested})
}

func (h *Handler) CancelRequest(c *gin.Context) {
	id := c.Param("id")
	userID := middleware.GetUserID(c)

	if err := h.bookSvc.CancelRequest(c.Request.Context(), id, userID); err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, gin.H{"message": "request cancelled"})
}

func (h *Handler) BatchCreate(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		response.BadRequest(c, "file is required")
		return
	}

	f, err := file.Open()
	if err != nil {
		response.Error(c, err)
		return
	}
	defer f.Close()

	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		response.Error(c, fmt.Errorf("failed to parse CSV"))
		return
	}

	var books []*domain.Book

	for i, record := range records {
		if i == 0 && record[0] == "title" {
			continue // skip header
		}

		// Validate mandatory fields
		if len(record) < 8 ||
			strings.TrimSpace(record[0]) == "" || // Title
			strings.TrimSpace(record[1]) == "" || // Author
			strings.TrimSpace(record[2]) == "" || // ISBN
			strings.TrimSpace(record[3]) == "" || // CoverURL
			strings.TrimSpace(record[4]) == "" || // Description
			strings.TrimSpace(record[5]) == "" || // Category
			strings.TrimSpace(record[6]) == "" || // Tags
			strings.TrimSpace(record[7]) == "" { // Topics

			response.BadRequest(c, fmt.Sprintf("Invalid data at row %d", i))
			return
		}

		// Parse tags and topics inline
		tags := []string{}
		for _, t := range strings.Split(record[6], ",") {
			if trimmed := strings.TrimSpace(t); trimmed != "" {
				tags = append(tags, trimmed)
			}
		}

		topics := []string{}
		for _, t := range strings.Split(record[7], ",") {
			if trimmed := strings.TrimSpace(t); trimmed != "" {
				topics = append(topics, trimmed)
			}
		}

		// Safe get for optional fields
		physicalCode := ""
		if len(record) > 8 {
			physicalCode = strings.TrimSpace(record[8])
		}

		maxReadingDays := 0
		if len(record) > 9 && strings.TrimSpace(record[9]) != "" {
			if val, err := strconv.Atoi(strings.TrimSpace(record[9])); err == nil {
				maxReadingDays = val
			}
		}

		books = append(books, &domain.Book{
			Title:          strings.TrimSpace(record[0]),
			Author:         strings.TrimSpace(record[1]),
			ISBN:           strings.TrimSpace(record[2]),
			CoverURL:       strings.TrimSpace(record[3]),
			Description:    strings.TrimSpace(record[4]),
			Category:       strings.TrimSpace(record[5]),
			Tags:           tags,
			Topics:         topics,
			PhysicalCode:   physicalCode,
			MaxReadingDays: maxReadingDays,
		})
	}

	// If validation passed, create all books
	var createdBooks []*domain.Book
	for _, book := range books {
		created, err := h.bookSvc.Create(c.Request.Context(), book)
		if err != nil {
			response.Error(c, fmt.Errorf("failed to create books: %v", err))
			return
		}
		createdBooks = append(createdBooks, created)
	}

	response.Success(c, gin.H{
		"success_count": len(createdBooks),
		"books":         createdBooks,
	})
}

// RegisterPublicRoutes registers public book endpoints (no authentication required)
func RegisterPublicRoutes(r *gin.RouterGroup, h *Handler) {
	books := r.Group("/books")
	{
		books.GET("", h.List)
		books.GET("/:id", h.GetByID)
		books.GET("/:id/requested", h.CheckBookRequested)
	}
}

// RegisterProtectedRoutes registers protected book endpoints (authentication required)
func RegisterProtectedRoutes(r *gin.RouterGroup, h *Handler) {
	books := r.Group("/books")
	{
		books.POST("", h.Create)
		books.PATCH("/:id", h.Update)
		books.DELETE("/:id", h.Delete)
		books.POST("/:id/request", h.RequestBook)
		books.DELETE("/:id/request", h.CancelRequest)
		books.POST("/:id/return", h.ReturnBook)
		books.POST("/batch", h.BatchCreate)
	}

	// User's book requests and history
	r.GET("/my-requests", h.GetUserRequests)
	r.GET("/my-reading-history", h.GetReadingHistory)
	r.GET("/my-books-on-hold", h.GetBooksOnHold)
}

func (h *Handler) ReturnBook(c *gin.Context) {
	id := c.Param("id")
	userID := middleware.GetUserID(c)

	if err := h.bookSvc.ReturnBook(c.Request.Context(), id, userID); err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, gin.H{"message": "book returned successfully"})
}

func (h *Handler) GetReadingHistory(c *gin.Context) {
	userID := middleware.GetUserID(c)

	history, err := h.bookSvc.GetReadingHistory(c.Request.Context(), userID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, history)
}

func (h *Handler) GetBooksOnHold(c *gin.Context) {
	userID := middleware.GetUserID(c)

	books, err := h.bookSvc.GetBooksOnHold(c.Request.Context(), userID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c, books)
}
