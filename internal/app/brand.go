// Package app contains the product modules.
package app

import "github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Cropmark", Tagline: "Show the part that matters",
	Description: "Cropmark is a self-hosted place for pictures of your screen. Take one, cover what is private before it leaves your browser, point at what matters, then ask about it, turn it into a guide or report a problem.",
	Repo:        "https://github.com/imranbru99/highlight-ai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "layers", Title: "One frame, then it stops", Text: "Your browser asks which window to show. Cropmark takes a single frame and ends the sharing at once. You can also paste, drop or choose a file."},
		{Icon: "shield", Title: "Covered means gone", Text: "Covers and crops are applied in your browser. The server only receives the finished picture, so there is no hidden original to leak."},
		{Icon: "search", Title: "Ask about one corner", Text: "Draw a frame around the part you mean. Before anything goes to a language model, you see the exact picture and the address it goes to."},
		{Icon: "list", Title: "Guides from pictures", Text: "Put pictures in order, write a line for each and share the result. Every version is kept, and a guide leaves as Markdown or as one HTML file."},
		{Icon: "help", Title: "Problem reports people can use", Text: "Picture, steps, what you expected and what happened, with a status and comments for the team."},
		{Icon: "clock", Title: "An end date for everything", Text: "Links expire and can have a password. Pictures that nobody uses can be deleted after a number of days you choose."},
	},
	FAQ: []platform.QA{
		{Q: "Can it see my screen?", A: "No. Cropmark is a web app. It has no picture until you paste, drop or choose one, or pick a window in your browser's own sharing dialog. It takes one frame and the sharing ends. It does not float above other programs, and it has no system-wide shortcut."},
		{Q: "What happens to the parts I cover?", A: "Your browser paints over them and sends the painted picture. The original stays on your computer. If you cover something later, the stored picture, its small preview, the text a model read from it and earlier questions about it are replaced or deleted."},
		{Q: "Do I need a language model?", A: "No. Taking pictures, the editor, covering, guides, reports, search over text you typed, sharing and export work without one. To ask about a picture or read its text, a manager connects a model that accepts pictures."},
		{Q: "What does the model get?", A: "The frame you drew, your question and a short fixed instruction. You see all of it before you send it. The answer is shown as text. Words inside a picture cannot start anything."},
		{Q: "Who can see my pictures?", A: "Only you, until you show one to the team or make a link. Workspace owners cannot open private pictures in the app. The person who runs the server can technically read the database and its backups."},
		{Q: "Can it tell me who is in a picture?", A: "No. Cropmark does not recognise people, and it instructs the model not to name or guess who somebody is."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Proof", Blurb: "For trying it with a colleague.", Limits: map[string]int64{"pictures": 100, "asks": 50, "seats": 3, "space": 500}, Perks: []string{"100 pictures a month", "50 questions a month", "500 MB for pictures", "3 seats"}},
		{Key: "team", Name: "Print", Blurb: "For a team that explains things every week.", Price: 1400, Limits: map[string]int64{"pictures": 3000, "asks": 2000, "seats": 20, "space": 20000}, Perks: []string{"3,000 pictures a month", "2,000 questions a month", "20 GB for pictures", "20 seats"}},
		{Key: "org", Name: "Edition", Blurb: "For support desks and larger companies.", Price: 6900, Limits: map[string]int64{"pictures": -1, "asks": -1, "seats": -1, "space": -1}, Perks: []string{"Unlimited pictures", "Unlimited questions", "Unlimited space", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/take", Label: "Take a picture", Icon: "layers", Min: "editor"}, {Href: "/app/pictures", Label: "Pictures", Icon: "file", Min: "viewer"}, {Href: "/app/guides", Label: "Guides", Icon: "list", Min: "viewer"}, {Href: "/app/reports", Label: "Reports", Icon: "help", Min: "viewer"}, {Href: "/app/collections", Label: "Collections", Icon: "folder", Min: "viewer"}, {Href: "/app/find", Label: "Search", Icon: "search", Min: "viewer"}, {Href: "/app/shares", Label: "Links", Icon: "share", Min: "viewer"}, {Href: "/app/rules", Label: "Keep and delete", Icon: "clock", Min: "viewer"},
	},
	Metrics: map[string]string{"pictures": "pictures", "asks": "questions"},
	Post: platform.Post{Title: "Cover it before you send it", Summary: "A picture of a screen often says more than you meant.",
		Body: "The error message is in the middle. Around it are the name of a customer, the subject of a private mail and the tab of your bank.\n\nBefore you send a picture, look at the four edges first and at the middle last. Cut away everything that does not explain the problem. Cover what remains with a solid block. Blurred text can sometimes be read again, a solid block cannot.\n\nCropmark removes covered areas from the picture itself. Set an end date as well, because most pictures are useful for a week."},
	About:     []string{"Printers put crop marks around a sheet to say which part is the picture and which part gets cut away. A screen needs the same marks.", "We think a picture of a screen should show one thing, hide the rest for good, and not stay around longer than somebody needs it."},
	DocsIntro: "Send pictures from your own scripts, and read the pictures, guides, reports and collections that your team can see.",
}
