package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"example.com/random-video-chat/backend/internals/cache"
	apphttp "example.com/random-video-chat/backend/internals/http"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	password := os.Getenv("RVC_MYSQL_PASSWORD")
	if password == "" {
		return errors.New("RVC_MYSQL_PASSWORD is required")
	}
	signingKey := os.Getenv("RVC_JWT_SIGNING_KEY")
	if len(signingKey) < 32 {
		return errors.New("RVC_JWT_SIGNING_KEY must contain at least 32 bytes")
	}

	mysqlConfig := mysqldriver.Config{
		User:         "random_video_chat",
		Passwd:       password,
		Net:          "tcp",
		Addr:         configuredAddr("RVC_MYSQL_ADDR", "RVC_MYSQL_PORT", "13306"),
		DBName:       "random_video_chat",
		Timeout:      3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	}
	db, err := gorm.Open(mysql.Open(mysqlConfig.FormatDSN()), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("connect to MySQL: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get MySQL connection pool: %w", err)
	}
	defer sqlDB.Close()

	redisClient := cache.NewClient(&redis.Options{Addr: configuredAddr("RVC_REDIS_ADDR", "RVC_REDIS_PORT", "16379")})
	defer redisClient.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err = redisClient.Ping(ctx).Err()
	cancel()
	if err != nil {
		return fmt.Errorf("connect to Redis: %w", err)
	}

	router, err := apphttp.NewRouter(db, redisClient, []byte(signingKey))
	if err != nil {
		return fmt.Errorf("create router: %w", err)
	}
	if err := router.SetTrustedProxies(nil); err != nil {
		return fmt.Errorf("configure router proxies: %w", err)
	}
	server := &http.Server{Handler: router, ReadHeaderTimeout: 5 * time.Second}
	listener, err := net.Listen("tcp", configuredAddr("RVC_HTTP_ADDR", "RVC_HTTP_PORT", "8080"))
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	log.Printf("Listening on http://%s", listener.Addr())
	return server.Serve(listener)
}

func configuredAddr(addrEnv, portEnv, defaultPort string) string {
	if addr := os.Getenv(addrEnv); addr != "" {
		return addr
	}
	port := os.Getenv(portEnv)
	if port == "" {
		port = defaultPort
	}
	return net.JoinHostPort("127.0.0.1", port)
}
