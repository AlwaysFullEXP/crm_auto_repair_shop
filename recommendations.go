package main

import (
	"errors"
	"strings"
)

type recommendationItem struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

var errRecommendations = errors.New("Проверьте текст, статус и количество рекомендаций.")

func legacyRecommendations(text string) []recommendationItem {
	if strings.TrimSpace(text) == "" {
		return []recommendationItem{}
	}
	return []recommendationItem{{Text: text, Status: "pending"}}
}

func setRecommendations(o *order, items []recommendationItem) error {
	if len(items) > 50 {
		return errRecommendations
	}
	list := make([]recommendationItem, 0, len(items))
	texts := make([]string, 0, len(items))
	for _, item := range items {
		item.Text = strings.TrimSpace(item.Text)
		if item.Status == "" {
			item.Status = "pending"
		}
		if item.Text == "" || (item.Status != "pending" && item.Status != "done" && item.Status != "deferred") {
			return errRecommendations
		}
		list = append(list, item)
		texts = append(texts, item.Text)
	}
	text := strings.Join(texts, "\n")
	if len(text) > 8000 {
		return errors.New("Сократите общий текст рекомендаций.")
	}
	o.RecommendationItems, o.Recommendations = list, text
	return nil
}
