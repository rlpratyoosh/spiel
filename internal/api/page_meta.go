package api

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"spiel/internal/redisstore"
)

const (
	metaMarkerStart = "<!-- spiel:meta:start -->"
	metaMarkerEnd   = "<!-- spiel:meta:end -->"
)

const (
	defaultMetaTitle       = "spiel - Private Browser Games"
	defaultMetaDescription = "Host a private game room with friends or launch a solo or daily run across Wordle, Word Bomb, Krillion, and Higher / Lower."
	defaultMetaThemeColor  = "#050a14"
	defaultMetaImagePath   = "/og/default.png"
)

var (
	roomCodeMetaRe = regexp.MustCompile(`^[A-Za-z0-9]{1,16}$`)
	gameSlugMetaRe = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

var gameThemeColors = map[string]string{
	"wordle":      "#04120c",
	"wordbomb":    "#180804",
	"krillion":    "#031018",
	"higherlower": "#10081c",
}

var gameOGImages = map[string]string{
	"wordle":      "/og/wordle.png",
	"wordbomb":    "/og/wordbomb.png",
	"krillion":    "/og/krillion.png",
	"higherlower": "/og/higherlower.png",
}

type pageMeta struct {
	Title       string
	Description string
	ImagePath   string
	ImageAlt    string
	ThemeColor  string
	Canonical   string
	OGType      string
	NoIndex     bool
}

func (s *Server) metaOrigin() string {
	if s.deps.Config == nil {
		return ""
	}
	if u := s.deps.Config.BaseURL; u != nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	raw := strings.TrimSpace(s.deps.Config.BaseURLRaw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *Server) absoluteURL(relPath string) string {
	origin := s.metaOrigin()
	if origin == "" {
		return relPath
	}
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}
	return origin + relPath
}

func (s *Server) gameThemeColor(slug string) string {
	if c, ok := gameThemeColors[slug]; ok {
		return c
	}
	return defaultMetaThemeColor
}

func (s *Server) gameOGImage(slug string) string {
	if p, ok := gameOGImages[slug]; ok {
		return p
	}
	return defaultMetaImagePath
}

func formatRoomStatusLabel(status redisstore.RoomStatus) string {
	switch status {
	case redisstore.RoomStatusLobby:
		return "Lobby"
	case redisstore.RoomStatusPlaying:
		return "In progress"
	case redisstore.RoomStatusPostMatch:
		return "Post-match"
	default:
		return "Open"
	}
}

func (s *Server) buildPageMeta(r *http.Request) pageMeta {
	rawPath := path.Clean(r.URL.Path)
	if rawPath == "." || rawPath == "" {
		rawPath = "/"
	}

	meta := pageMeta{
		Title:       defaultMetaTitle,
		Description: defaultMetaDescription,
		ImagePath:   defaultMetaImagePath,
		ImageAlt:    defaultMetaTitle,
		ThemeColor:  defaultMetaThemeColor,
		Canonical:   s.absoluteURL(rawPath),
		OGType:      "website",
	}

	switch {
	case rawPath == "/":
		return meta

	case rawPath == "/login":
		meta.Title = "Sign in | spiel"
		meta.Description = "Sign in to spiel for private browser game nights and daily challenges with friends."
		meta.ImageAlt = meta.Title
		return meta

	case rawPath == "/stats":
		meta.Title = "Stats | spiel"
		meta.Description = "Track your match history, wins, streaks, and scores across every spiel game."
		meta.ImageAlt = meta.Title
		meta.NoIndex = true
		return meta

	case strings.HasPrefix(rawPath, "/leaderboard/"):
		slug := strings.ToLower(strings.TrimPrefix(rawPath, "/leaderboard/"))
		slug = strings.TrimSuffix(slug, "/")
		if gameSlugMetaRe.MatchString(slug) && s.deps.Registry != nil {
			if plugin, ok := s.deps.Registry.Get(slug); ok {
				gm := plugin.Meta()
				meta.Title = gm.Name + " Leaderboard | spiel"
				meta.Description = fmt.Sprintf("See top players and high scores for %s on spiel. %s", gm.Name, gm.Tagline)
				meta.ImagePath = s.gameOGImage(slug)
				meta.ImageAlt = meta.Title
				meta.ThemeColor = s.gameThemeColor(slug)
				return meta
			}
		}
		meta.Title = "Leaderboard | spiel"
		meta.Description = "Explore top players and high scores across spiel games."
		meta.ImageAlt = meta.Title
		return meta

	case strings.HasPrefix(rawPath, "/room/"):
		code := strings.ToUpper(strings.TrimPrefix(rawPath, "/room/"))
		code = strings.TrimSuffix(code, "/")
		if !roomCodeMetaRe.MatchString(code) {
			meta.Title = "Join Room | spiel"
			meta.Description = "Join a private game room on spiel and play with friends."
			meta.ImageAlt = meta.Title
			meta.NoIndex = true
			return meta
		}
		meta.Canonical = s.absoluteURL("/room/" + code)
		meta.NoIndex = true
		meta.Title = fmt.Sprintf("Join Room %s | spiel", code)
		meta.Description = fmt.Sprintf("Join private game room %s on spiel. Host a game night with friends across Wordle, Word Bomb, Krillion, and Higher / Lower.", code)
		meta.ImageAlt = meta.Title

		if s.deps.Rooms != nil {
			if preview, err := s.deps.Rooms.GetRoomPreview(r.Context(), code); err == nil && preview != nil {
				statusLabel := formatRoomStatusLabel(preview.Status)
				playerWord := "players"
				if preview.PlayerCount == 1 {
					playerWord = "player"
				}
				sel := strings.ToLower(strings.TrimSpace(preview.SelectedGame))
				if sel != "" && s.deps.Registry != nil {
					if plugin, ok := s.deps.Registry.Get(sel); ok {
						gm := plugin.Meta()
						meta.Title = fmt.Sprintf("Join %s Room %s | spiel", gm.Name, code)
						meta.Description = fmt.Sprintf("Join private %s room %s on spiel (%s, %d/%d %s). %s", gm.Name, code, statusLabel, preview.PlayerCount, preview.MaxOccupancy, playerWord, gm.Tagline)
						meta.ImagePath = s.gameOGImage(sel)
						meta.ImageAlt = fmt.Sprintf("%s on spiel - Room %s", gm.Name, code)
						meta.ThemeColor = s.gameThemeColor(sel)
						return meta
					}
				}
				meta.Description = fmt.Sprintf("Join private game room %s on spiel (%s, %d/%d %s). Pick a game and play with friends.", code, statusLabel, preview.PlayerCount, preview.MaxOccupancy, playerWord)
			}
		}
		return meta

	case strings.HasPrefix(rawPath, "/solo/"):
		meta.Title = "Solo Match | spiel"
		meta.Description = "Play a solo or daily challenge on spiel across Wordle, Word Bomb, Krillion, and Higher / Lower."
		meta.ImageAlt = meta.Title
		meta.NoIndex = true
		return meta

	default:
		return meta
	}
}

func (s *Server) renderMetaBlock(meta pageMeta) string {
	esc := html.EscapeString
	imageURL := s.absoluteURL(meta.ImagePath)
	ogType := meta.OGType
	if ogType == "" {
		ogType = "website"
	}
	themeColor := meta.ThemeColor
	if themeColor == "" {
		themeColor = defaultMetaThemeColor
	}

	var b strings.Builder
	b.WriteString(metaMarkerStart)
	b.WriteByte('\n')
	fmt.Fprintf(&b, "  <title>%s</title>\n", esc(meta.Title))
	fmt.Fprintf(&b, "  <meta name=\"description\" content=\"%s\">\n", esc(meta.Description))
	fmt.Fprintf(&b, "  <meta name=\"theme-color\" content=\"%s\">\n", esc(themeColor))
	if meta.NoIndex {
		b.WriteString("  <meta name=\"robots\" content=\"noindex, nofollow\">\n")
	}
	if meta.Canonical != "" && strings.HasPrefix(meta.Canonical, "http") {
		fmt.Fprintf(&b, "  <link rel=\"canonical\" href=\"%s\">\n", esc(meta.Canonical))
	}
	b.WriteString("  <meta property=\"og:site_name\" content=\"spiel\">\n")
	fmt.Fprintf(&b, "  <meta property=\"og:type\" content=\"%s\">\n", esc(ogType))
	fmt.Fprintf(&b, "  <meta property=\"og:title\" content=\"%s\">\n", esc(meta.Title))
	fmt.Fprintf(&b, "  <meta property=\"og:description\" content=\"%s\">\n", esc(meta.Description))
	if meta.Canonical != "" && strings.HasPrefix(meta.Canonical, "http") {
		fmt.Fprintf(&b, "  <meta property=\"og:url\" content=\"%s\">\n", esc(meta.Canonical))
	}
	fmt.Fprintf(&b, "  <meta property=\"og:image\" content=\"%s\">\n", esc(imageURL))
	b.WriteString("  <meta property=\"og:image:type\" content=\"image/png\">\n")
	b.WriteString("  <meta property=\"og:image:width\" content=\"1200\">\n")
	b.WriteString("  <meta property=\"og:image:height\" content=\"630\">\n")
	fmt.Fprintf(&b, "  <meta property=\"og:image:alt\" content=\"%s\">\n", esc(meta.ImageAlt))
	b.WriteString("  <meta name=\"twitter:card\" content=\"summary_large_image\">\n")
	fmt.Fprintf(&b, "  <meta name=\"twitter:title\" content=\"%s\">\n", esc(meta.Title))
	fmt.Fprintf(&b, "  <meta name=\"twitter:description\" content=\"%s\">\n", esc(meta.Description))
	fmt.Fprintf(&b, "  <meta name=\"twitter:image\" content=\"%s\">\n", esc(imageURL))
	fmt.Fprintf(&b, "  <meta name=\"twitter:image:alt\" content=\"%s\">\n", esc(meta.ImageAlt))
	b.WriteString("  ")
	b.WriteString(metaMarkerEnd)
	return b.String()
}

func (s *Server) injectPageMeta(indexHTML []byte, r *http.Request) []byte {
	src := string(indexHTML)
	startIdx := strings.Index(src, metaMarkerStart)
	endIdx := strings.Index(src, metaMarkerEnd)
	if startIdx == -1 || endIdx == -1 || endIdx < startIdx {
		return indexHTML
	}
	endIdx += len(metaMarkerEnd)
	meta := s.buildPageMeta(r)
	block := s.renderMetaBlock(meta)
	return []byte(src[:startIdx] + block + src[endIdx:])
}
