module github.com/MartinSimango/ticketer

go 1.27.0

// The TypeScript and Tauri trees hold no Go code of ours.
ignore (
	./node_modules
	./src-tauri
)

require github.com/stretchr/testify v1.12.1

require go.yaml.in/yaml/v3 v3.0.5 // indirect
