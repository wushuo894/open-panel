package model

import (
	"fmt"
	"net/http"
	"time"
)

// Result 统一 JSON 响应结构。
type Result[T any] struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    T      `json:"data"`
	T       int64  `json:"t"`
}

func Ok[T any](data T) Result[T] {
	return Result[T]{
		Code:    200,
		Message: "success",
		Data:    data,
		T:       time.Now().UnixMilli(),
	}
}

func OkEmpty() Result[any] {
	return Result[any]{
		Code:    200,
		Message: "success",
		Data:    nil,
		T:       time.Now().UnixMilli(),
	}
}

func Error(code int, message string) Result[any] {
	return Result[any]{
		Code:    code,
		Message: message,
		Data:    nil,
		T:       time.Now().UnixMilli(),
	}
}

// AppError 表示带 HTTP 状态码的业务错误，对应原 Java 中的 IllegalArgumentException (400) 和 IllegalStateException (409)。
type AppError struct {
	Status  int
	Message string
	Err     error
}

func (e *AppError) Error() string {
	return e.Message
}

func (e *AppError) Unwrap() error {
	return e.Err
}

func BadRequest(msg string) error {
	return &AppError{Status: http.StatusBadRequest, Message: msg}
}

func BadRequestf(format string, args ...any) error {
	return &AppError{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, args...)}
}

func Conflict(msg string) error {
	return &AppError{Status: http.StatusConflict, Message: msg}
}

func Conflictf(format string, args ...any) error {
	return &AppError{Status: http.StatusConflict, Message: fmt.Sprintf(format, args...)}
}

// AuthPayloads
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type PasswordChange struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type UsernameChange struct {
	CurrentPassword string `json:"currentPassword"`
	NewUsername     string `json:"newUsername"`
}

type LoginResult struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	Username  string `json:"username"`
}

// WebScanModels
type ScanRequest struct {
	Target    string `json:"target"`
	StartPort int    `json:"startPort"`
	EndPort   int    `json:"endPort"`
}

type LinkMetadataRequest struct {
	Url string `json:"url"`
}

type Candidate struct {
	Id          string `json:"id"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Url         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	IconUrl     string `json:"iconUrl"`
	StatusCode  int    `json:"statusCode"`
}

type ScanJob struct {
	Id          string      `json:"id"`
	Target      string      `json:"target"`
	StartPort   int         `json:"startPort"`
	EndPort     int         `json:"endPort"`
	Total       int         `json:"total"`
	Scanned     int         `json:"scanned"`
	Status      string      `json:"status"`
	StartedAt   int64       `json:"startedAt"`
	CompletedAt int64       `json:"completedAt"`
	Error       string      `json:"error"`
	Results     []Candidate `json:"results"`
}

// DockerUpdateModels
type DockerOverview struct {
	Available  bool            `json:"available"`
	Error      string          `json:"error"`
	Containers []ContainerInfo `json:"containers"`
	ActiveJob  *DockerJob      `json:"activeJob"`
}

type ContainerInfo struct {
	Id              string `json:"id"`
	Name            string `json:"name"`
	Image           string `json:"image"`
	ImageId         string `json:"imageId"`
	LatestImageId   string `json:"latestImageId"`
	State           string `json:"state"`
	Status          string `json:"status"`
	UptimeSeconds   int64  `json:"uptimeSeconds"`
	UpdateChecked   bool   `json:"updateChecked"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Updatable       bool   `json:"updatable"`
	Self            bool   `json:"self"`
	Reason          string `json:"reason"`
	CheckError      string `json:"checkError"`
}

type UpdateRequest struct {
	ContainerId string `json:"containerId"`
}

type ComposeView struct {
	ContainerId   string `json:"containerId"`
	ContainerName string `json:"containerName"`
	Filename      string `json:"filename"`
	Content       string `json:"content"`
}

type ImageCleanupResult struct {
	DeletedImages  int   `json:"deletedImages"`
	RemovedTags    int   `json:"removedTags"`
	SkippedImages  int   `json:"skippedImages"`
	SpaceReclaimed int64 `json:"spaceReclaimed"`
}

type ImageCleanupRequest struct {
	ImageIds []string `json:"imageIds"`
}

type ImageCleanupPreview struct {
	Images    []UnusedImage `json:"images"`
	TotalSize int64         `json:"totalSize"`
}

type UnusedImage struct {
	Id            string   `json:"id"`
	CleanupTarget string   `json:"cleanupTarget"`
	TagOnly       bool     `json:"tagOnly"`
	References    []string `json:"references"`
	Size          int64    `json:"size"`
}

type DockerJob struct {
	Id             string   `json:"id"`
	Type           string   `json:"type"`
	Status         string   `json:"status"`
	Phase          string   `json:"phase"`
	ContainerId    string   `json:"containerId"`
	ContainerName  string   `json:"containerName"`
	Image          string   `json:"image"`
	Progress       int      `json:"progress"`
	CompletedItems int      `json:"completedItems"`
	TotalItems     int      `json:"totalItems"`
	Cancellable    bool     `json:"cancellable"`
	StartedAt      int64    `json:"startedAt"`
	CompletedAt    int64    `json:"completedAt"`
	Error          string   `json:"error"`
	Logs           []JobLog `json:"logs"`
}

type JobLog struct {
	Timestamp int64  `json:"timestamp"`
	Level     string `json:"level"`
	Message   string `json:"message"`
}
