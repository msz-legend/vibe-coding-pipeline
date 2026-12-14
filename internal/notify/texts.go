package notify

// NotificationTexts is the single source of truth for the three exact texts.
// The 「」 marks in the requirement are quotation delimiters, not literal text.
func Completed(userName, title string) string {
	return userName + " 完成了 task " + title
}

func Deleted(title string) string {
	return "task " + title + " 已删除"
}

func Reminder(title string) string {
	return "task " + title + " 即将结束"
}
