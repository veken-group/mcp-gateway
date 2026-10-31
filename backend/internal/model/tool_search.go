package model

import "time"

// SearchConfig keeps credentials out of every management response.
type SearchConfig struct {
	Scope         string `gorm:"primaryKey"`
	Version       int64
	Payload       string
	EmbeddingKey  string `json:"-"`
	GenerationKey string `json:"-"`
}

func (SearchConfig) TableName() string { return "mcp_search_config" }

type SearchProvider struct {
	BaseURL string `json:"baseURL"`
	Model   string `json:"model"`
}
type SearchSettings struct {
	Version                int64          `json:"version"`
	ToolGenerationEnabled  bool           `json:"toolGenerationEnabled"`
	SearchRerankThinking   string         `json:"searchRerankThinking,omitempty"`
	SearchRerankEnabled    bool           `json:"searchRerankEnabled"`
	EntryGenerationEnabled bool           `json:"entryGenerationEnabled"`
	Embedding              SearchProvider `json:"embedding"`
	Generation             SearchProvider `json:"generation"`
	HasEmbeddingKey        bool           `json:"hasEmbeddingKey"`
	HasGenerationKey       bool           `json:"hasGenerationKey"`
}
type SearchSettingsInput struct {
	SearchSettings
	EmbeddingKey  *string `json:"embeddingKey"`
	GenerationKey *string `json:"generationKey"`
}

type SearchDescriptions struct {
	Search   string `json:"search"`
	Describe string `json:"describe"`
	Execute  string `json:"execute"`
}
type SearchEntry struct {
	Disabled      bool               `json:"-"`
	Scope         string             `json:"scope" gorm:"primaryKey"`
	Version       int64              `json:"version"`
	Mode          string             `json:"mode"`
	Published     SearchDescriptions `json:"published" gorm:"serializer:json"`
	PublishedHash string             `json:"publishedHash"`
	Draft         SearchDescriptions `json:"draft" gorm:"serializer:json"`
	DraftHash     string             `json:"draftHash"`
	HasDraft      bool               `json:"hasDraft"`
}

func (SearchEntry) TableName() string { return "mcp_search_entries" }

type SearchEntryView struct {
	SearchEntry
	Enabled        bool               `json:"enabled"`
	Label          string             `json:"label"`
	Path           string             `json:"path"`
	SourceHash     string             `json:"sourceHash"`
	Defaults       SearchDescriptions `json:"defaults"`
	Effective      SearchDescriptions `json:"effective"`
	PublishedStale bool               `json:"publishedStale"`
	DraftStale     bool               `json:"draftStale"`
	ToolCount      int                `json:"toolCount"`
	IndexedCount   int                `json:"indexedCount"`
}
type ToolEnrichment struct {
	Purpose string   `json:"purpose"`
	Tags    []string `json:"tags"`
	Aliases []string `json:"aliases"`
}
type SearchProfile struct {
	ToolID        uint           `json:"toolId" gorm:"primaryKey;autoIncrement:false"`
	Version       int64          `json:"version"`
	Published     ToolEnrichment `json:"published" gorm:"serializer:json"`
	PublishedHash string         `json:"publishedHash"`
	Draft         ToolEnrichment `json:"draft" gorm:"serializer:json"`
	DraftHash     string         `json:"draftHash"`
	HasDraft      bool           `json:"hasDraft"`
}

func (SearchProfile) TableName() string { return "mcp_search_profiles" }

type SearchProfileView struct {
	SearchProfile
	SourceHash     string `json:"sourceHash"`
	Definition     any    `json:"definition"`
	PublishedStale bool   `json:"publishedStale"`
	DraftStale     bool   `json:"draftStale"`
}
type SearchVector struct {
	ToolID      uint      `gorm:"primaryKey;autoIncrement:false"`
	Fingerprint string    `gorm:"index"`
	Vector      []float64 `gorm:"serializer:json"`
	UpdatedAt   time.Time
}

func (SearchVector) TableName() string { return "mcp_search_vectors" }

type ToolSearchHit struct {
	Name        string  `json:"name"`
	Server      string  `json:"server"`
	Description string  `json:"description"`
	Score       float64 `json:"score"`
	ReadOnly    *bool   `json:"readOnly,omitempty"`
}
type ToolSearchResult struct {
	Tools    []ToolSearchHit `json:"tools"`
	Reranked bool            `json:"reranked,omitempty"`
	// Uncertain preserves the legacy contract: non-exact candidates require definition review; it is not calibrated confidence.
	Uncertain bool   `json:"uncertain"`
	Warning   string `json:"warning,omitempty"`
	Hint      string `json:"hint"`
	HasMore   bool   `json:"hasMore"`
}
