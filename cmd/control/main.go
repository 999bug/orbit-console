package main

import (
	"flag"
	"log"
	"os"

	"orbit-console/internal/control"
)

var buildVersion = "dev"

func main() {
	listen := flag.String("listen", env("ORBITCONSOLE_LISTEN", ":8080"), "HTTP listen address")
	dataDir := flag.String("data-dir", env("ORBITCONSOLE_DATA_DIR", "./data"), "data directory")
	publicURL := flag.String("public-url", env("ORBITCONSOLE_PUBLIC_URL", "http://localhost:8080"), "public URL used by agents")
	adminUsername := flag.String("admin-username", env("ORBITCONSOLE_ADMIN_USERNAME", "admin"), "initial admin username")
	adminPassword := flag.String("admin-password", os.Getenv("ORBITCONSOLE_ADMIN_PASSWORD"), "initial admin password")
	agentBinDir := flag.String("agent-bin-dir", env("ORBITCONSOLE_AGENT_BIN_DIR", "./bin"), "directory containing Linux agent binaries")
	workerJar := flag.String("worker-jar", env("ORBITCONSOLE_WORKER_JAR", ""), "Hadoop Worker JAR path (default: <agent-bin-dir>/hadoop-worker.jar)")
	workerJarDir := flag.String("worker-jar-dir", env("ORBITCONSOLE_WORKER_JAR_DIR", ""), "Directory containing per-platform Hadoop Worker JARs hadoop-worker-<platform>.jar")
	workerJarBaseURL := flag.String("worker-jar-base-url", env("ORBITCONSOLE_WORKER_JAR_BASE_URL", ""), "Base URL/template for on-demand Worker JAR downloads")
	version := flag.String("version", buildVersion, "build version")
	flag.Parse()

	server, err := control.NewServer(control.Config{
		Listen:           *listen,
		DataDir:          *dataDir,
		PublicURL:        *publicURL,
		AdminUsername:    *adminUsername,
		AdminPassword:    *adminPassword,
		AgentBinDir:      *agentBinDir,
		WorkerJarPath:    *workerJar,
		WorkerJarDir:     *workerJarDir,
		WorkerJarBaseURL: *workerJarBaseURL,
		Version:          *version,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer server.Close()
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
