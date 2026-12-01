//go:build linux || darwin

// The web server starts this program for one request. It has no local listener.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cgi"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"mgimo/backend/internal/api"
	"mgimo/backend/internal/config"
)

func main() {
	c, err := config.Load()
	if err != nil {
		slog.Error("настройки CGI недоступны", "reason", err.Error())
		if os.Getenv("REQUEST_METHOD") != "" {
			fmt.Print("Status: 503 Service Unavailable\r\nContent-Type: application/json\r\nCache-Control: no-store\r\n\r\n{\"code\":\"UNAVAILABLE\"}")
		}
		return
	}
	if err := cgi.Serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := serve(w, r, c); err != nil {
			slog.Error("CGI не удалось обработать запрос", "reason", err.Error())
			http.Error(w, "Сервис временно недоступен", http.StatusServiceUnavailable)
		}
	})); err != nil {
		slog.Error("некорректный CGI-запрос")
	}
}

func serve(w http.ResponseWriter, r *http.Request, c config.Config) error {
	origin, err := url.Parse(c.Origin)
	if err != nil || origin.Scheme != "https" || !c.SecureCookies {
		return errors.New("CGI требует HTTPS и защищённые cookie")
	}
	if r.TLS == nil || !strings.EqualFold(r.Host, origin.Host) {
		http.Error(w, "Откройте API по HTTPS на домене портала", http.StatusForbidden)
		return nil
	}
	if !strings.HasPrefix(r.URL.Path, "/api/v1/MGIMO/") {
		http.NotFound(w, r)
		return nil
	}
	stateDir := os.Getenv("CGI_STATE_DIR")
	if !filepath.IsAbs(stateDir) {
		return errors.New("CGI_STATE_DIR должен быть закрытым каталогом с абсолютным путём")
	}
	fi, err := os.Stat(stateDir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
		return errors.New("CGI_STATE_DIR должен иметь права 0700")
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	pg, err := pgxpool.ParseConfig(c.DatabaseURL)
	if err != nil {
		return errors.New("некорректный DATABASE_URL")
	}
	pg.MaxConns = min(c.MaxConnections, 2)
	pg.MinConns = 0
	pg.ConnConfig.ConnectTimeout = 6 * time.Second
	pg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	db, err := pgxpool.NewWithConfig(ctx, pg)
	if err != nil {
		return errors.New("не удалось создать пул PostgreSQL")
	}
	defer db.Close()

	var mongoDB *mongo.Database
	// Connections are opened lazily. A chat outage should not slow down other routes.
	overview := r.URL.Path == "/api/v1/MGIMO/admin/overview"
	if c.MongoURI != "" && (strings.HasPrefix(r.URL.Path, "/api/v1/MGIMO/messages/") || overview) {
		client, err := mongo.Connect(options.Client().ApplyURI(c.MongoURI).SetMaxPoolSize(2).
			SetMinPoolSize(0).SetServerSelectionTimeout(5 * time.Second))
		if err == nil {
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_ = client.Disconnect(ctx)
			}()
			if !overview || client.Ping(ctx, nil) == nil {
				mongoDB = client.Database(c.MongoDatabase)
			}
		}
	}
	app, err := api.NewWithRequestLimiter(db, mongoDB, c, (&fileLimiter{dir: stateDir}).allow)
	if err != nil {
		return errors.New("не удалось подготовить обработчики")
	}
	app.Handler().ServeHTTP(w, r.WithContext(ctx))
	return nil
}
