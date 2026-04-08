package models

import "time"

type Recommendation struct {
	CategoryID         string     `json:"CategoryId"`
	BaselineItemName   string     `json:"BaselineItemName"`
	RecommendationType string     `json:"RecommendationType"`
	Items              []BaseItem `json:"Items"`
}

type HomeSection struct {
	ID                 string     `json:"Id"`
	Kind               string     `json:"Kind"`
	Title              string     `json:"Title"`
	Items              []BaseItem `json:"Items"`
	TotalRecordCount   int        `json:"TotalRecordCount"`
	RecommendationType string     `json:"RecommendationType,omitempty"`
	BaselineItemName   string     `json:"BaselineItemName,omitempty"`
}

type HomeResponse struct {
	UserID      string        `json:"UserId"`
	GeneratedAt time.Time     `json:"GeneratedAt"`
	Sections    []HomeSection `json:"Sections"`
}
