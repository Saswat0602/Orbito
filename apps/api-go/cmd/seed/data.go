package main

import (
	"github.com/google/uuid"
)

const defaultSeedPassword = "password123"

var seedNamespace = uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")

func deterministicID(key string) uuid.UUID {
	return uuid.NewSHA1(seedNamespace, []byte("orbito-seed:"+key))
}

type seedUser struct {
	Key           string
	Email         string
	Username      string
	FirstName     string
	LastName      string
	Role          string
	OrgRole       string
	Status        string
	EmailVerified bool
	Bio           string
	Avatar        string
	Timezone      string
	MobileNumber  string
}

type seedStatus struct {
	Name      string
	Color     string
	Category  string
	Position  int32
	IsDefault bool
}

type seedLabel struct {
	Name        string
	Color       string
	Description string
}

type seedTask struct {
	Key         string
	Number      int32
	Title       string
	Description string
	Type        string
	Priority    string
	StatusName  string
	StoryPoints int32
	AssigneeKey string
	ReporterKey string
	LabelName   string
}

// seedUsers matches apps/frontend/src/components/auth/seededUsers.ts.
var seedUsers = []seedUser{
	{
		Key:           "admin",
		Email:         "admin@orbito.io",
		Username:      "admin",
		FirstName:     "Admin",
		LastName:      "User",
		Role:          "SUPER_ADMIN",
		OrgRole:       "OWNER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "System administrator with full access to all features",
		Timezone:      "UTC",
		MobileNumber:  "+10000000001",
	},
	{
		Key:           "jane",
		Email:         "jane.smith@orbito.io",
		Username:      "janesmith",
		FirstName:     "Jane",
		LastName:      "Smith",
		Role:          "MANAGER",
		OrgRole:       "MANAGER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "Product Manager with 8+ years of experience in agile development",
		Avatar:        "https://images.unsplash.com/photo-1494790108755-2616b612b606?w=150",
		Timezone:      "America/Los_Angeles",
		MobileNumber:  "+10000000003",
	},
	{
		Key:           "john",
		Email:         "john.doe@orbito.io",
		Username:      "johndoe",
		FirstName:     "John",
		LastName:      "Doe",
		Role:          "MEMBER",
		OrgRole:       "MEMBER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "Senior Frontend Developer specializing in React and TypeScript",
		Avatar:        "https://images.unsplash.com/photo-1472099645785-5658abf4ff4e?w=150",
		Timezone:      "America/New_York",
		MobileNumber:  "+10000000002",
	},
	{
		Key:           "mike",
		Email:         "mike.wilson@orbito.io",
		Username:      "mikewilson",
		FirstName:     "Mike",
		LastName:      "Wilson",
		Role:          "MEMBER",
		OrgRole:       "MEMBER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "Backend Developer focused on Node.js, NestJS, and PostgreSQL",
		Avatar:        "https://images.unsplash.com/photo-1507003211169-0a1dd7228f2d?w=150",
		Timezone:      "Europe/London",
		MobileNumber:  "+10000000004",
	},
	{
		Key:           "sarah",
		Email:         "sarah.jones@orbito.io",
		Username:      "sarahjones",
		FirstName:     "Sarah",
		LastName:      "Jones",
		Role:          "MEMBER",
		OrgRole:       "MEMBER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "UI/UX Designer passionate about creating intuitive user experiences",
		Avatar:        "https://images.unsplash.com/photo-1438761681033-6461ffad8d80?w=150",
		Timezone:      "Australia/Sydney",
		MobileNumber:  "+10000000005",
	},
	{
		Key:           "alex",
		Email:         "alex.brown@orbito.io",
		Username:      "alexbrown",
		FirstName:     "Alex",
		LastName:      "Brown",
		Role:          "MEMBER",
		OrgRole:       "MEMBER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "DevOps Engineer specializing in cloud infrastructure and automation",
		Avatar:        "https://images.unsplash.com/photo-1500648767791-00dcc994a43e?w=150",
		Timezone:      "America/Chicago",
		MobileNumber:  "+10000000006",
	},
	{
		Key:           "emma",
		Email:         "emma.davis@orbito.io",
		Username:      "emmadavis",
		FirstName:     "Emma",
		LastName:      "Davis",
		Role:          "VIEWER",
		OrgRole:       "VIEWER",
		Status:        "ACTIVE",
		EmailVerified: true,
		Bio:           "QA Analyst ensuring quality across all product features",
		Avatar:        "https://images.unsplash.com/photo-1544005313-94ddf0286df2?w=150",
		Timezone:      "Europe/Berlin",
		MobileNumber:  "+10000000007",
	},
	{
		Key:           "tom",
		Email:         "tom.garcia@orbito.io",
		Username:      "tomgarcia",
		FirstName:     "Tom",
		LastName:      "Garcia",
		Role:          "MEMBER",
		OrgRole:       "MEMBER",
		Status:        "PENDING",
		EmailVerified: false,
		Bio:           "Junior Developer eager to learn and contribute (Pending verification)",
		Timezone:      "America/Denver",
		MobileNumber:  "+10000000008",
	},
}

var defaultStatuses = []seedStatus{
	{Name: "To Do", Color: "#6366f1", Category: "TODO", Position: 1, IsDefault: true},
	{Name: "In Progress", Color: "#f59e0b", Category: "IN_PROGRESS", Position: 2, IsDefault: false},
	{Name: "In Review", Color: "#8b5cf6", Category: "IN_PROGRESS", Position: 3, IsDefault: false},
	{Name: "Done", Color: "#10b981", Category: "DONE", Position: 4, IsDefault: false},
}

var defaultTransitions = [][2]string{
	{"To Do", "In Progress"},
	{"In Progress", "In Review"},
	{"In Progress", "Done"},
	{"In Review", "To Do"},
	{"In Review", "Done"},
}

var defaultLabels = []seedLabel{
	{Name: "backend", Color: "#3b82f6", Description: "Go API and backend services"},
	{Name: "frontend", Color: "#10b981", Description: "Next.js UI and client state"},
	{Name: "infra", Color: "#f59e0b", Description: "Database, Redis, and deployment"},
	{Name: "design", Color: "#ec4899", Description: "UI/UX and design system"},
}

var demoTasks = []seedTask{
	{
		Key:         "t1",
		Number:      1,
		Title:       "Finalize OIDC SSO callback token exchange",
		Description: "Verify httpOnly cookie rotation and session revocation across browser reloads.",
		Type:        "TASK",
		Priority:    "HIGH",
		StatusName:  "In Progress",
		StoryPoints: 5,
		AssigneeKey: "mike",
		ReporterKey: "jane",
		LabelName:   "backend",
	},
	{
		Key:         "t2",
		Number:      2,
		Title:       "Polish Kanban board LexoRank drag interactions",
		Description: "Ensure optimistic column moves reconcile cleanly with WebSocket updates.",
		Type:        "STORY",
		Priority:    "MEDIUM",
		StatusName:  "In Review",
		StoryPoints: 3,
		AssigneeKey: "john",
		ReporterKey: "jane",
		LabelName:   "frontend",
	},
	{
		Key:         "t3",
		Number:      3,
		Title:       "Audit Obsidian contrast tokens on Sprint modal",
		Description: "Verify WCAG AA contrast ratios on dark zinc panels and secondary actions.",
		Type:        "TASK",
		Priority:    "MEDIUM",
		StatusName:  "To Do",
		StoryPoints: 2,
		AssigneeKey: "sarah",
		ReporterKey: "admin",
		LabelName:   "design",
	},
	{
		Key:         "t4",
		Number:      4,
		Title:       "Configure PostgreSQL 16 backup retention policy",
		Description: "Set up automated daily snapshots and point-in-time recovery verification.",
		Type:        "TASK",
		Priority:    "HIGH",
		StatusName:  "Done",
		StoryPoints: 3,
		AssigneeKey: "alex",
		ReporterKey: "admin",
		LabelName:   "infra",
	},
}
