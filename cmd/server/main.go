package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"github.com/industrial-attachment/office-management-backend/internal/config"
	"github.com/industrial-attachment/office-management-backend/internal/handler"
	"github.com/industrial-attachment/office-management-backend/internal/middleware"
	"github.com/industrial-attachment/office-management-backend/internal/model"
	"github.com/industrial-attachment/office-management-backend/internal/repository"
	"github.com/industrial-attachment/office-management-backend/internal/service"
)

func main() {
	// Load configuration
	cfg := config.NewConfig()

	// Initialize database
	db := config.InitDatabase(cfg)
	defer config.CloseDatabase(db)

	// Backfill per-project task_id for existing rows (avoid AutoMigrate NOT NULL failure)
	// Steps:
	// 1) Add nullable column `task_id` if it doesn't exist
	// 2) Populate null task_id values with row_number() partitioned by project_id
	// 3) Set NOT NULL and create unique index on (project_id, task_id)
	if err := db.Exec(`ALTER TABLE tasks ADD COLUMN IF NOT EXISTS task_id bigint`).Error; err != nil {
		log.Printf("⚠ Warning: failed to add task_id column: %v", err)
	} else {
		// populate missing task_id values per project
		if err := db.Exec(`UPDATE tasks SET task_id = sub.rn FROM (SELECT id, row_number() OVER (PARTITION BY project_id ORDER BY id) AS rn FROM tasks) AS sub WHERE tasks.id = sub.id AND tasks.task_id IS NULL`).Error; err != nil {
			log.Printf("⚠ Warning: failed to populate task_id values: %v", err)
		} else {
			// set NOT NULL and ensure unique index exists
			if err := db.Exec(`ALTER TABLE tasks ALTER COLUMN task_id SET NOT NULL`).Error; err != nil {
				log.Printf("⚠ Warning: failed to set task_id NOT NULL: %v", err)
			}
			if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_project_task ON tasks (project_id, task_id)`).Error; err != nil {
				log.Printf("⚠ Warning: failed to create unique index idx_project_task: %v", err)
			}
		}
	}

	// Auto migrate models
	if err := db.AutoMigrate(
		&model.User{},
		&model.Session{},
		&model.Permission{},
		&model.RolePermission{},
		&model.ProjectRole{},
		&model.Task{},
		&model.Employee{},
		&model.Project{},
	); err != nil {
		log.Fatalf("Failed to auto migrate models: %v", err)
	}

	// Initialize repositories
	userRepo := repository.NewUserRepository(db)
	sessionRepo := repository.NewSessionRepository(db)
	permRepo := repository.NewPermissionRepository(db)
	rpRepo := repository.NewRolePermissionRepository(db)
	projRoleRepo := repository.NewProjectRoleRepository(db)
	employeeRepo := repository.NewEmployeeRepository(db)
	projectRepo := repository.NewProjectRepository(db)
	taskRepo := repository.NewTaskRepository(db)

	// Initialize services
	userService := service.NewUserService(userRepo)
	authService := service.NewAuthService(userService, sessionRepo, cfg)
	rbacService := service.NewRBACService(userRepo, permRepo, rpRepo, projRoleRepo)
	employeeService := service.NewEmployeeService(employeeRepo)
	projectService := service.NewProjectService(projectRepo)
	taskService := service.NewTaskService(taskRepo, userRepo)
	userHandler := handler.NewUserHandler(userService)
	authHandler := handler.NewAuthHandler(authService)
	rbacHandler := handler.NewRBACHandler(rbacService)
	employeeHandler := handler.NewEmployeeHandler(employeeService)
	projectHandler := handler.NewProjectHandler(projectService)
	taskHandler := handler.NewTaskHandler(taskService)

	// Initialize Gin router
	router := gin.Default()
	_ = router.SetTrustedProxies([]string{"127.0.0.1"})

	// Routes
	api := router.Group("/api")
	{
		v1 := api.Group("/v1")
		{
			// ── Public auth routes ──────────────────────────────
			auth := v1.Group("/auth")
			{
				auth.POST("/login", authHandler.Login)
			}

			// ── Public user routes ──────────────────────────────
			users := v1.Group("/users")
			{
				users.POST("", userHandler.CreateUser)
				users.GET("", userHandler.ListUsers)
				users.GET("/:id", userHandler.GetUser)
			}
		}

		// ── Protected routes (require valid session) ────────
		v1Protected := api.Group("/v1")
		v1Protected.Use(middleware.AuthMiddleware(cfg, authService))
		{
			// Protected auth routes
			protectedAuth := v1Protected.Group("/auth")
			{
				protectedAuth.POST("/logout", authHandler.Logout)
				protectedAuth.POST("/logout-all", authHandler.LogoutAll)
				protectedAuth.GET("/me", authHandler.Me)
			}

			// Protected user routes
			users := v1Protected.Group("/users")
			{
				users.PUT("/:id",
					middleware.RequirePermission(rbacService, "users:update"),
					userHandler.UpdateUser,
				)
				users.DELETE("/:id",
					middleware.RequirePermission(rbacService, "users:delete"),
					userHandler.DeleteUser,
				)
			}

			// ── System role management (super_admin only) ───
			roles := v1Protected.Group("/roles")
			{
				roles.PUT("/system",
					middleware.RequireRole(model.RoleSuperAdmin),
					rbacHandler.AssignSystemRole,
				)
				roles.GET("/permissions", rbacHandler.GetPermissions)
			}

			// ── Project CRUD ───────────────────────────────
			projects := v1Protected.Group("/projects")
			{
				// Task creation and listing (authenticated users only, no specific permission)
				projects.POST("/:project_id/tasks",
					taskHandler.CreateTask,
				)

				projects.GET("/:project_id/tasks",
					taskHandler.ListTasksByProject,
				)
				projects.GET("", projectHandler.ListProjects)
				projects.GET("/:project_id", projectHandler.GetProject)
				projects.POST("",
					middleware.RequirePermission(rbacService, "projects:create"),
					projectHandler.CreateProject,
				)
				projects.PUT("/:project_id",
					middleware.RequirePermission(rbacService, "projects:update"),
					projectHandler.UpdateProject,
				)
				projects.DELETE("/:project_id",
					middleware.RequirePermission(rbacService, "projects:delete"),
					projectHandler.DeleteProject,
				)

				// ── Project role management ─────────────────
				projects.POST("/:project_id/roles",
					middleware.RequirePermission(rbacService, "projects:assign_role"),
					rbacHandler.AssignProjectRole,
				)
				projects.GET("/:project_id/roles",
					rbacHandler.GetProjectMembers,
				)
				projects.PUT("/:project_id/roles/:user_id",
					middleware.RequirePermission(rbacService, "projects:assign_role"),
					rbacHandler.UpdateProjectRole,
				)
				projects.DELETE("/:project_id/roles/:user_id",
					middleware.RequirePermission(rbacService, "projects:assign_role"),
					rbacHandler.RevokeProjectRole,
				)

				// Project-scoped task routes (use composite key project_id + task_id)
				// Ownership-based access control: task creators can only modify their own tasks
				projects.GET("/:project_id/tasks/:task_id",
					taskHandler.GetTask,
				)
				projects.PUT("/:project_id/tasks/:task_id",
					taskHandler.UpdateTask,
				)
				projects.PATCH("/:project_id/tasks/:task_id/status",
					taskHandler.UpdateTaskStatus,
				)
				projects.DELETE("/:project_id/tasks/:task_id",
					taskHandler.DeleteTask,
				)
			}

			// v1Protected.PATCH("/tasks/:id/status",
			// 	middleware.RequirePermission(rbacService, "tasks:update"),
			// 	taskHandler.UpdateTaskStatus,
			// )

			// Global task routes (support PATCH /tasks/:id/status as requested)
			tasksGlobal := v1Protected.Group("/tasks")
			{
				tasksGlobal.PATCH("/:id/status",
					taskHandler.UpdateTaskStatus,
				)
			}

			// ── Task routes (super_admin restricted) ────────
			// When task endpoints are added, apply the restriction:
			// tasks := v1Protected.Group("/tasks")
			// tasks.POST("", middleware.RestrictSuperAdminTaskModification(), taskHandler.Create)
			// tasks.PUT("/:id", middleware.RestrictSuperAdminTaskModification(), taskHandler.Update)
			// tasks.DELETE("/:id", middleware.RestrictSuperAdminTaskModification(), taskHandler.Delete)

			// ── Employee routes ─────────────────────────────
			employees := v1Protected.Group("/employees")
			{
				employees.GET("", employeeHandler.ListEmployees)
				employees.GET("/:id", employeeHandler.GetEmployee)
				employees.POST("",
					middleware.RequirePermission(rbacService, "employees:create"),
					employeeHandler.CreateEmployee,
				)
				employees.PUT("/:id",
					middleware.RequirePermission(rbacService, "employees:update"),
					employeeHandler.UpdateEmployee,
				)
				employees.DELETE("/:id",
					middleware.RequirePermission(rbacService, "employees:delete"),
					employeeHandler.DeleteEmployee,
				)
			}
		}
	}

	// Health check endpoint
	router.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"status": "healthy",
		})
	})

	log.Printf("✓ Server starting on %s", cfg.GetServerAddress())
	if err := router.Run(cfg.GetServerAddress()); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
