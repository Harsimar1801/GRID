package projectbundle

import (
	"path"
	"strings"

	"grid.local/grid/internal/runtimeprofile"
)

// Closed descriptors are the v1 dependency policy. Never evaluate a submitted
// build language to discover dependencies. Each tool uses only its pinned image.
var buildDescriptors = map[runtimeprofile.Kind]struct{ file, content string }{
	"cmake": {"CMakeLists.txt", `cmake_minimum_required(VERSION 3.18)
project(grid LANGUAGES C CXX)
file(GLOB sources CONFIGURE_DEPENDS src/*.c src/*.cpp)
add_library(grid STATIC ${sources})`},
	"maven": {"pom.xml", `<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>grid</groupId>
  <artifactId>grid</artifactId>
  <version>1</version>
  <properties>
    <maven.compiler.release>17</maven.compiler.release>
    <project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>
    <project.build.outputTimestamp>2020-01-01T00:00:00Z</project.build.outputTimestamp>
  </properties>
</project>`},
	"gradle": {"build.gradle", `apply plugin: 'java'
jar {
    archiveName = 'grid.jar'
    preserveFileTimestamps = false
    reproducibleFileOrder = true
}`},
	"go": {"go.mod", `module grid.local/example

go 1.19`},
	"node": {"package.json", `{"name":"grid","version":"1.0.0","private":true,"scripts":{"build":"node build.js"}}`},
}

func isDescriptor(name string) bool {
	for _, d := range buildDescriptors {
		if name == d.file {
			return true
		}
	}
	return false
}
func buildOnly(name string) bool {
	return path.Ext(name) == ".go" || path.Ext(name) == ".js" || isDescriptor(name) && !inputType(name)
}

func buildManifest(m Manifest, files map[string]bool) bool {
	d := buildDescriptors[m.Runtime]
	if !files[d.file] || m.EntryPoint != "" || len(m.Inputs)+len(m.Dependencies)+len(m.Jars) != 0 || len(m.Sources) < 1 || len(m.Sources) > 64 {
		return false
	}
	seen := map[string]bool{ManifestName: true, d.file: true}
	for _, s := range m.Sources {
		if !files[s] || seen[s] {
			return false
		}
		seen[s] = true
		ext := path.Ext(s)
		switch m.Runtime {
		case runtimeprofile.CMake:
			if path.Dir(s) != "src" || (ext != ".cpp" && ext != ".c" && ext != ".h" && ext != ".hpp") {
				return false
			}
		case runtimeprofile.Maven, runtimeprofile.Gradle:
			if !strings.HasPrefix(s, "src/main/java/") || ext != ".java" {
				return false
			}
		case runtimeprofile.Go:
			if path.Dir(s) != "." || ext != ".go" || strings.HasSuffix(s, "_test.go") {
				return false
			}
		case runtimeprofile.Node:
			if ext != ".js" || s != "build.js" && !strings.HasPrefix(s, "src/") {
				return false
			}
		}
	}
	if m.Runtime == runtimeprofile.Node && !seen["build.js"] {
		return false
	}
	for name, file := range files {
		if file && !seen[name] {
			return false
		}
	}
	return true
}
