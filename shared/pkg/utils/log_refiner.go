package utils

import (
	"io"
	"regexp"
	"strings"
	"sync"
)

// LogRefiner is an io.Writer that filters out noise from build logs.
type LogRefiner struct {
	writer io.Writer
	// Patterns to completely hide
	hidePatterns []*regexp.Regexp
	// Pattern to strip from the beginning of kept lines (e.g. Docker timestamps)
	stripPattern *regexp.Regexp
	// Pattern to strip ANSI escape sequences
	ansiPattern *regexp.Regexp
	// buffer for partial lines
	buf string
	// lastStep tracks the last status message to avoid duplicates
	lastStep string
	// mutex for thread safety (Stdout and Stderr use the same refiner)
	mu sync.Mutex
}

type logTransformation struct {
	pattern     *regexp.Regexp
	replacement string
}

var railpackBrandPattern = regexp.MustCompile(`(?i)\brailpack\b`)

// NewLogRefiner creates a new LogRefiner.
func NewLogRefiner(w io.Writer) *LogRefiner {
	return &LogRefiner{
		writer: w,
		hidePatterns: []*regexp.Regexp{
			regexp.MustCompile(`^(?:#\d+\s+[0-9.]+\s*)?INFO\s+(?:\d+\s+)?cache (imports|exports):\s*\[\s*\]\s*$`),
			regexp.MustCompile("(?i)(the [`']?railpack\\.json[`']? format is still evolving|customize https://railpack\\.com/config/excluding-files|applying default exclude patterns)"),
			regexp.MustCompile(`(?i)https?://(?:www\.)?railpack\.com(?:/|\b)`),
			regexp.MustCompile(`^(Deploy|Starting Docker Build\.\.\.)$`),
			regexp.MustCompile(`^[|│]?\s*(Run:|docker run\b.*)\s*[|│]?$`),
			regexp.MustCompile(`^[|│](?:\s*[|│])*$`),
			// 1. Hide ALL Docker/BuildKit step headers and status lines (lines starting with #num but no timestamp)
			regexp.MustCompile(`^#\d+(?:\s+[^0-9]|$)`),

			// 2. Hide specific noise from the output lines (lines that DO have timestamps)
			regexp.MustCompile(`^#\d+\s+[0-9.]+\s+(checking for |checking whether |checking |creating |compiling |/bin/sh | cc |mkdir \.?libs|LD_LIBRARY_PATH|Libraries have been installed|Build complete|Don't forget to run|find \. -name|rm -rf|Purging |OK: |Executing busybox|Get:|Fetched|Reading|Building|Selecting|Preparing|Unpacking|Setting up|Processing|Configuring for:|PHP Api Version:|Zend Module Api No:|Zend Extension Api No:|Appending configuration tag|config\.status:creating|\( *[0-9]+/[0-9]+\) (Upgrading|Installing|Purging))`),

			// 3. Hide Composer & NPM specific noise from output lines (Audits, Funding, Vulnerabilities)
			regexp.MustCompile(`^#\d+\s+[0-9.]+\s*([0-9]+/[0-9]+\s\[|\d+ packages you are using|Use the .*composer fund|npm notice|run .*npm fund|packages are looking for funding|[a-zA-Z]+ severity vulnerabilities|To address all issues|npm warn config production|npm audit|Run .*npm audit|audited .* packages|found .* vulnerabilities)`),

			// 4. Hide Laravel specific progress dots (the long lines of dots in package discovery)
			regexp.MustCompile(`\[90m\.`),

			// 4.5 Hide progress bars that output excessive carriage returns (pip, npm, curl)
			regexp.MustCompile(`(━━━━━━━━━━━━━━━━━━━━|\[[=->]{5,}\]|\s+[0-9.]+/[0-9.]+\s(MB|kB|B)\s|ETA\s+0:0|100%\s+\|\s*█)`),

			// 5. Hide Railpack branding, metadata headers, and ALL step commands
			regexp.MustCompile(`(INFO No package manager|╭─|│ Railpack|╰─|⚠ The config|↳ Output directory|  Packages|  ──────────)`),
			// Hide Railpack package table rows (node, caddy, bun, python, go, etc.)
			regexp.MustCompile(`^\s*(node|caddy|bun|python|go|ruby|java|php|deno|mise)\s+│`),
			// Hide Railpack step commands EXCEPT build/install commands (those get transformed below)
			regexp.MustCompile(`^\s+\$\s+(caddy|mise|chmod|chown|cp|mv|mkdir|rm|ln|cat|echo|sed|awk|tar|curl|wget|git)\s`),
			regexp.MustCompile(`^\s+\$\s+[a-z]+\s+(run\s+(dev|start|serve|watch|preview)|test|lint|format)\s`),
			// Hide build steps
			regexp.MustCompile(`^\s*(↳|▸|Steps)`),
			// Hide Railpack start command warnings and configuration instructions
			regexp.MustCompile(`(?i)(no start command detected|specify a start command|to configure your start command|railpack will check)`),
			regexp.MustCompile(`(?i)(a "start" script in your package\.json|a "main" field in your package\.json|an index\.js or index\.ts file in your project root)`),
			regexp.MustCompile(`(?i)(if you have a static site, you can set the RAILPACK_SPA_OUTPUT_DIR|containing the directory of your built static files)`),
			regexp.MustCompile(`(?i)(^\s*"scripts":\s*\{\s*$|^\s*"start":\s*"node\s+index\.js"\s*$|^\s*\}\s*$)`),
			regexp.MustCompile(`(?i)(^\s*"main":\s*"src/server\.js"\s*$)`),

			// 6. Hide final Docker metadata (Except the build time which we will transform)
			regexp.MustCompile(`(Loaded image:|Run with \x60docker run)`),

			// 7. General Infrastructure & Hash Noise
			regexp.MustCompile(`sha256:[a-f0-9]{64}`),
			regexp.MustCompile(`(resolving|transferring context|loading secrets|docker-image://|\[2mmise\[0m)`),

			// 8. Hide lines that are just a Docker timestamp and nothing else (empty lines from build)
			regexp.MustCompile(`^#\d+\s+[0-9.]+\s*$`),

			// 9. Hide Docker/Railpack error blocks and separators
			regexp.MustCompile(`^-{4,}$`),                                          // ------ separators
			regexp.MustCompile(`^\s*>\s+.+:$`),                                     // > bun install --frozen-lockfile:
			regexp.MustCompile(`^[0-9]+\.[0-9]+\s+`),                               // 0.254 bun install... (timestamp-prefixed duplicate lines)
			regexp.MustCompile(`(ERRO failed to solve|unrecognized image format)`), // Internal Docker errors

			// 10. Hide Yarn / pnpm specific noise
			regexp.MustCompile(`(YN\d{4}:)`), // Yarn Berry status codes
			regexp.MustCompile(`(Packages: \+|Progress:|Already up to date|Lockfile is up to date)`), // pnpm progress

			// 11. Hide pip / Python build noise
			regexp.MustCompile(`(Collecting |Requirement already satisfied|Using cached|Downloading .+\.whl|Building wheel for|Created wheel for)`),
			regexp.MustCompile(`(Downloading .+tar\.gz|Installing build dependencies:|Getting requirements to build wheel:|Installing backend dependencies:|Rust not found, installing|Python reports SOABI:|Computed rustc target|Installation directory:|Rustup already downloaded|Installing rust to|warn: It looks like you have|warn: \/root\/\.cache\/|warn: Rustup will install|warn: instead of the one inferred|info: profile set to|info: setting default host triple|warn: Updating existing toolchain|info: syncing channel updates|info: default toolchain set to|Checking if cargo is installed|Running \x60maturin|📦 Including license|🍹 Building a mixed python/rust|🐍 Found CPython|🔗 Found pyo3|📡 Using build options|Compiling [a-zA-Z0-9_\-]+ v[0-9.]+|cargo:rustc-cfg=|cargo:rerun-if-changed=|error: failed-wheel-build-for-install|Failed to build installable wheels)`),
			regexp.MustCompile(`(process didn't exit successfully:|thread 'main' panicked at|note: run with \x60RUST_BACKTRACE=1\x60|warning: build failed, waiting for other jobs|💥 maturin failed|Caused by:|Cargo build finished with|Error: command .* returned non-zero|ERROR: Failed building wheel)`),

			// 12. Hide Go module noise
			regexp.MustCompile(`(go: downloading |go: finding |go: extracting )`),

			// 13. Hide Ruby/Bundler noise
			regexp.MustCompile(`(Fetching gem metadata|Resolving dependencies\.\.\.|Using bundler|Installing .+ with native extensions|Bundled gems are installed)`),

			// 14. Hide Deno noise
			regexp.MustCompile(`(Download https://deno\.land|Check file://)`),

			// 15. Hide Nixpacks metadata (alternative to Railpack)
			regexp.MustCompile(`(Nixpacks|nixpacks|nix-support|\/nix\/store\/)`),

			// 16. General infrastructure leak prevention
			regexp.MustCompile(`^(#\d+\s+[0-9.]+\s*)?(COPY|RUN|ADD|WORKDIR|FROM|ENV|EXPOSE|CMD|ENTRYPOINT|ARG|LABEL|VOLUME|STOPSIGNAL|HEALTHCHECK|SHELL|ONBUILD)\s`), // Dockerfile instructions
			regexp.MustCompile(`(\/app\/storage\/|\/tmp\/build|\/var\/cache\/|\.docker\/|layer already exists|Pushing image|Pulling from|Build starting\.\.\.)`),     // Internal paths & Docker ops
			regexp.MustCompile(`^[a-f0-9]{12}$`), // Short container/layer IDs

			// 17. Hide Dockerfile source code leaks in error output
			regexp.MustCompile(`^Dockerfile:\d+`),         // Dockerfile:112
			regexp.MustCompile(`^\s*\d+\s+\|`),            // 111 |     # Production asset build  /  112 | >>> RUN ...
			regexp.MustCompile(`^ERROR: failed to build`), // ERROR: failed to build: failed to solve: process...
			regexp.MustCompile(`^\s*>\s+\[.+\]\s+RUN\s`),  // > [frontend 13/15] RUN if [ -f package.json ]...
			regexp.MustCompile(`(shtool|Extension .+ is missing|Installing missing extensions|Configuring extension|Configuring libtool|appending configuration tag|Generating files|configure: |config\.status:)`), // PHP extension build noise

			// 18. Laravel framework output that leaks internal paths and infrastructure
			regexp.MustCompile(`storage/app/public.*public/storage`), // php artisan storage:link output
			regexp.MustCompile(`Discovered Package:`),                // php artisan package:discover internal list
			regexp.MustCompile(`Package manifest generated`),         // package:discover completion
			// (Removed generated optimized autoload from here to allow it)
			regexp.MustCompile(`Configuration cache`),                                             // php artisan config:cache
			regexp.MustCompile(`Route cache`),                                                     // php artisan route:cache
			regexp.MustCompile(`(Compiled views cleared|View cache cleared|Views compiled)`),      // php artisan view:cache/clear
			regexp.MustCompile(`(application key|APP_KEY|key:generate)`),                          // APP_KEY related warnings
			regexp.MustCompile(`\/var\/www\/html`),                                                // Internal container path
			regexp.MustCompile(`(Writing .+ to disk|Manifest compiled|Compiling common classes)`), // Laravel optimization internals
			regexp.MustCompile(`(npm warn|npm WARN)`),                                             // npm warnings (deprecated packages, peer deps)
			regexp.MustCompile(`\d+ vulnerabilities \(`),                                          // npm audit summary
			regexp.MustCompile(`To address (all )?issues`),                                        // npm audit suggestion
			regexp.MustCompile(`(run.*npm audit|npm audit fix)`),                                  // npm audit fix suggestion
			regexp.MustCompile(`Browserslist.*outdated`),                                          // caniuse-lite outdated warning
			regexp.MustCompile(`npx browserslist`),                                                // browserslist update suggestion
			regexp.MustCompile(`Can't resolve.*/app/resources`),                                   // webpack resolve errors exposing container paths
			regexp.MustCompile(`in '/app`),                                                        // webpack/node resolve context path
			regexp.MustCompile(`(libtool: |make: |cc |install: |strip )`),                         // Build tool noise
			regexp.MustCompile(`(Entering directory|Leaving directory)`),                          // Make directory noise
			regexp.MustCompile(`(Circular .* dependency dropped)`),                                // JIT circular dependency noise
			regexp.MustCompile(`(Installing shared extensions|shared_alloc|ZendAccelerator)`),     // PHP internal build noise

			// 19. Hide Railpack/Nixpacks toolchain management (mise, node, bun install noise)
			regexp.MustCompile(`(mise\b|\[\d+/\d+\]\s+(install|download|extract|generate))`),
			regexp.MustCompile(`^(#\d+\s+[0-9.]+\s*)?(v\d+\.\d+\.\d+|✓ installed)$`),                               // Generic version and success checkmarks
			regexp.MustCompile(`(Hit:\d+ http:\/\/deb\.debian\.org|bookworm InRelease)`),                           // Debian/Apt repository noise
			regexp.MustCompile(`(warn: incorrect peer dependency|note: try re-running without --frozen-lockfile)`), // Bun noise

			// 20. Hide APT/dpkg noise (Reading database, package installation stats, triggers)
			regexp.MustCompile(`(NEW packages will be installed|upgraded, .* newly installed|get [0-9.]+ [kMG]?B of archives|After this operation, [0-9.]+ [kMG]?B|debconf: delaying|Reading database \.\.\.|files and directories currently installed|Selecting previously unselected|Preparing to unpack|Unpacking |Setting up |Processing triggers)`),

			// 21. Hide curl/wget/bash progress bars and bun install messages
			regexp.MustCompile(`^([#=O\-\s]+|\s*\d+\.\d+%|[#=O\-\s]+\d+\.\d+%)$`),
			regexp.MustCompile(`(Executing bash-|bun was installed successfully|Manually add the directory|export BUN_INSTALL|export PATH=.*BUN_INSTALL|To get started, run:|bun --help)`),

			// 22. Hide verbose Composer/NPM dependency download, install, and lock lines
			regexp.MustCompile(`^(#\d+\s+[0-9.]+\s*)?-\s*(Downloading|Installing|Locking)\s+`),
			regexp.MustCompile(`Verifying lock file contents`),

			// 21. Hide Vite/Rollup internal progress noise but ALLOW asset table, version, and build timing
			regexp.MustCompile(`(transforming\.\.\.|\d+\s+modules? transformed|rendering chunks\.\.\.|computing gzip size\.\.\.|Some chunks are larger than .* after minification|Using dynamic import\(\)|build\.rollupOptions\.output\.manualChunks|build\.chunkSizeWarningLimit)`),

			// 23. Hide lone fragment lines left over after ANSI/prefix stripping
			regexp.MustCompile(`^\s*transformed\.\s*$`),

			// 22. Hide internal env vars but ALLOW package manager summaries
			regexp.MustCompile(`(RAILPACK_|NIXPACKS_|PAAS_|NPM_CONFIG_|NODE_ENV=)`),

			// 24. Hide npm warn config (e.g. npm warn config production) which occurs outside docker buildkit
			regexp.MustCompile(`npm warn config (production|global|only|\[redacted\])`),
		},
		stripPattern: regexp.MustCompile(`^#\d+\s+[0-9.]+[ \t]?`),
		ansiPattern:  regexp.MustCompile(`\x1B\[[0-9;]*[a-zA-Z]`),
	}
}

var buildTransformations = []logTransformation{
	// Ensure custom PROGRESS echo statements pass through gracefully
	{regexp.MustCompile(`.*\[PROGRESS\]\s+(.*)`), ">> $1"},

	// Transform Railpack $ commands into clean "> command" format
	{regexp.MustCompile(`^\s*\$\s*(npm|pnpm|yarn|bun)\s+(install|ci|i|add)\b.*`), "> $1 $2"},
	{regexp.MustCompile(`^\s*\$\s*(npm|pnpm|yarn|bun)\s+run\s+(build|prod|production)\b.*`), "> $1 run $2"},
	{regexp.MustCompile(`^\s*\$\s*(composer)\s+(install|update|dump-autoload)\b.*`), "> $1 $2"},
	{regexp.MustCompile(`^\s*\$\s*(php)\s+(artisan)\s+(.*)`), "> $1 $2 $3"},
	{regexp.MustCompile(`^\s*\$\s*(pip|pip3|python)\s+(install|setup\.py)\b.*`), "> $1 $2"},
	{regexp.MustCompile(`^\s*\$\s*(go)\s+(build|install|mod)\b.*`), "> $1 $2"},
	{regexp.MustCompile(`^\s*\$\s*(bundle|rake|gem)\s+(install|exec)\b.*`), "> $1 $2"},
	// Hide any remaining $ commands that weren't transformed (infrastructure noise)
	{regexp.MustCompile(`^\s*\$\s+.+`), ""},

	// Transform Python/Rust build errors
	{regexp.MustCompile(`^error:\s+subprocess-exited-with-error`), ">> Dependency build failed"},
	{regexp.MustCompile(`^error:\s+failed to run custom build command for\s+\x60(.+)\x60`), ">> Failed to compile native extension for $1"},

	// Keep one useful dependency summary per package manager.
	{regexp.MustCompile(`^Installing collected packages:\s*(.+)`), "Dependencies: $1"},
	{regexp.MustCompile(`^Successfully installed(?:\s+.*)?$`), "✓ Python dependencies installed"},
	{regexp.MustCompile(`^Package operations:\s*(.+)`), "Dependencies: $1"},
	{regexp.MustCompile(`^Bundle complete!.*`), "✓ Ruby dependencies installed"},
	{regexp.MustCompile(`^added (\d+) packages?.*$`), "✓ Node dependencies installed ($1 packages)"},

	// Transform progress indicators
	{regexp.MustCompile(`^\[\d+/\d+\]\s+(install|download|extracting).*`), "Installing dependencies..."},
	{regexp.MustCompile(`^\[\d+/\d+\]\s+(build|generate|compiling).*`), "Building application..."},
	{regexp.MustCompile(`^↳ Using config.*`), "Detected configuration..."},

	// Transform final build status lines
	{regexp.MustCompile(`^\s*(?:INFO\s+)?[|│]?\s*Successfully built image in\s+([0-9.]+(?:ms|s|m))\s*[|│]?\s*$`), "✓ Image built in $1"},

	{regexp.MustCompile(`^(Generating|Generated) optimized autoload files.*`), "Optimizing autoload files..."},
}

func (r *LogRefiner) Write(p []byte) (n int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.write(p)
}

func (r *LogRefiner) write(p []byte) (n int, err error) {
	// Add current write to buffer
	r.buf += string(p)

	// Process the buffer
	for {
		// Find next complete line (\n)
		idxN := strings.Index(r.buf, "\n")
		if idxN == -1 {
			break // No more complete lines
		}

		line := r.buf[:idxN]
		r.buf = r.buf[idxN+1:]

		// Simulate terminal \r overwrite by only keeping the last segment
		if lastCR := strings.LastIndex(line, "\r"); lastCR != -1 {
			line = line[lastCR+1:]
		}

		cleanedLine := r.stripPattern.ReplaceAllString(line, "")
		cleanedLine = r.ansiPattern.ReplaceAllString(cleanedLine, "")
		cleanedLine = strings.TrimRight(cleanedLine, " \t\r")
		matchLine := strings.TrimSpace(cleanedLine)

		shouldHide := false
		for _, pattern := range r.hidePatterns {
			if pattern.MatchString(line) || pattern.MatchString(cleanedLine) || pattern.MatchString(matchLine) {
				shouldHide = true
				break
			}
		}

		if !shouldHide {
			if matchLine != "" {
				// Apply transformations
				isStatus := false
				for _, t := range buildTransformations {
					if t.pattern.MatchString(cleanedLine) {
						cleanedLine = t.pattern.ReplaceAllString(cleanedLine, t.replacement)
						isStatus = true
						break
					}
				}

				// Skip lines that became empty after transformation (infrastructure noise)
				if cleanedLine == "" {
					continue
				}

				cleanedLine = railpackBrandPattern.ReplaceAllString(cleanedLine, "builder")

				if isStatus {
					if cleanedLine == r.lastStep {
						continue // Skip duplicate status message
					}
					r.lastStep = cleanedLine
				} else {
					r.lastStep = "" // Reset last step if it's a real log line
				}

				if _, err := r.writer.Write([]byte(cleanedLine + "\n")); err != nil {
					return len(p), err
				}
			}
		}
	}

	return len(p), nil
}

// Flush writes any remaining buffered data to the underlying writer.
func (r *LogRefiner) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if strings.TrimSpace(r.buf) != "" {
		_, err := r.write([]byte("\n"))
		return err
	}
	r.buf = ""
	return nil
}
