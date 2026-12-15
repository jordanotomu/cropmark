import { defineConfig } from "@playwright/test";

const root = { cwd: "..", reuseExistingServer: !process.env.CI, timeout: 120_000 };

export default defineConfig({
  testDir: ".",
  fullyParallel: true,
  reporter: "list",
  use: {
    baseURL: "http://127.0.0.1:8097",
    // Locally this drives the Chrome that is already installed.
    channel: process.env.CI ? undefined : "chrome",
  },
  webServer: [
    { ...root, command: "go run testdata/demo/serve.go -addr 127.0.0.1:8098", url: "http://127.0.0.1:8098/good" },
    { ...root, command: "go run ./cmd/cropmark serve --allow-private --addr 127.0.0.1:8097", url: "http://127.0.0.1:8097/" },
    { ...root, command: "go run ./cmd/cropmark serve --addr 127.0.0.1:8096", url: "http://127.0.0.1:8096/" },
  ],
});
