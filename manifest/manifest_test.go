package manifest

import (
	"strings"
	"testing"
)

func depsOf(t *testing.T, file, content string) (map[string]Dep, []string) {
	t.Helper()
	r, err := Parse(file, []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Dep{}
	for _, d := range r.Deps {
		m[d.Name] = d
	}
	return m, r.Warnings
}

func TestRequirementsTxt(t *testing.T) {
	m, warns := depsOf(t, "requirements.txt", `
# comment
requests==2.31.0
Flask_SQLAlchemy [async] == 3.0.5  # trailing
numpy>=1.24
django~=4.2
pytest
urllib3==1.26.*
cryptography==41.0.0 ; python_filter < "3.12" \
    --hash=sha256:abc
git+https://github.com/x/y.git#egg=y
-r base.txt
--index-url https://example.com/simple
`)
	want := map[string]string{"requests": "2.31.0", "flask-sqlalchemy": "3.0.5", "cryptography": "41.0.0", "numpy": "", "django": "", "pytest": "", "urllib3": ""}
	for n, v := range want {
		d, ok := m[n]
		if !ok || d.Version != v || d.Source != "pypi" {
			t.Errorf("%s: %+v (want version %q)", n, d, v)
		}
	}
	if m["numpy"].Spec != ">=1.24" || m["urllib3"].Spec != "==1.26.*" || m["pytest"].Spec != "" {
		t.Errorf("specs: %+v %+v", m["numpy"], m["urllib3"])
	}
	if len(m) != len(want) {
		t.Errorf("unexpected deps: %v", m)
	}
	if len(warns) != 2 { // the URL requirement and -r base.txt
		t.Errorf("warnings: %v", warns)
	}
}

func TestPackageJSON(t *testing.T) {
	m, warns := depsOf(t, "sub/dir/package.json", `{
 "dependencies": {"lodash":"4.17.21","express":"^4.18.2","react":"latest","@babel/core":"7.23.0","pkg":"npm:real-pkg@1.2.3","mine":"git+https://github.com/a/b.git","shorthand":"user/repo","local":"file:../local","star":"*"},
 "devDependencies": {"jest":"~29.0.0"}}`)
	check := func(n, ver, spec string) {
		d, ok := m[n]
		if !ok || d.Version != ver || d.Spec != spec || d.Source != "npm" {
			t.Errorf("%s: %+v want version=%q spec=%q", n, d, ver, spec)
		}
	}
	check("lodash", "4.17.21", "")
	check("express", "", "^4.18.2")
	check("react", "", "")
	check("star", "", "")
	check("@babel/core", "7.23.0", "")
	check("real-pkg", "1.2.3", "") // npm: alias resolves to the real package
	check("jest", "", "~29.0.0")
	if _, ok := m["mine"]; ok || len(warns) != 3 {
		t.Errorf("git/file/shorthand deps are not registry packages: warns=%v", warns)
	}
}

func TestPackageLockV3(t *testing.T) {
	m, _ := depsOf(t, "package-lock.json", `{"lockfileVersion":3,"packages":{
	 "":{"name":"app"},
	 "node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz"},
	 "node_modules/a/node_modules/@scope/b":{"version":"2.0.0","resolved":"https://registry.npmjs.org/x"},
	 "node_modules/linked":{"link":true,"resolved":"../linked"}}}`)
	if m["lodash"].Version != "4.17.21" || m["@scope/b"].Version != "2.0.0" || len(m) != 2 {
		t.Errorf("%v", m)
	}
}

func TestGoMod(t *testing.T) {
	m, _ := depsOf(t, "go.mod", `module x
go 1.22
require github.com/a/b v1.2.3
require (
	github.com/c/d v0.4.0 // indirect
	golang.org/x/text v0.14.0
)
replace github.com/a/b => ../b
`)
	if m["github.com/a/b"].Version != "v1.2.3" || m["github.com/c/d"].Version != "v0.4.0" || m["golang.org/x/text"].Source != "golang" || len(m) != 3 {
		t.Errorf("%v", m)
	}
}

func TestPOM(t *testing.T) {
	m, warns := depsOf(t, "pom.xml", `<project><version>1.0</version>
 <properties><jackson.version>2.18.4</jackson.version></properties>
 <dependencyManagement><dependencies><dependency><groupId>org.slf4j</groupId><artifactId>slf4j-api</artifactId><version>2.0.9</version></dependency></dependencies></dependencyManagement>
 <dependencies>
  <dependency><groupId>com.fasterxml.jackson.core</groupId><artifactId>jackson-databind</artifactId><version>${jackson.version}</version></dependency>
  <dependency><groupId>org.slf4j</groupId><artifactId>slf4j-api</artifactId></dependency>
  <dependency><groupId>junit</groupId><artifactId>junit</artifactId><version>[4.0,5.0)</version></dependency>
  <dependency><groupId>org.x</groupId><artifactId>bom-managed</artifactId></dependency>
 </dependencies></project>`)
	if m["com.fasterxml.jackson.core:jackson-databind"].Version != "2.18.4" || m["org.slf4j:slf4j-api"].Version != "2.0.9" {
		t.Errorf("properties and dependencyManagement must resolve: %v", m)
	}
	if m["junit:junit"].Spec != "[4.0,5.0)" || m["org.x:bom-managed"].Version != "" || len(warns) != 1 {
		t.Errorf("%v %v", m, warns)
	}
}

func TestNuGet(t *testing.T) {
	m, _ := depsOf(t, "App.csproj", `<Project><ItemGroup>
	 <PackageReference Include="Newtonsoft.Json" Version="12.0.3" />
	 <PackageReference Include="Serilog" Version="[2.0,3.0)" />
	 <PackageReference Include="Floating"><Version>1.0.0</Version></PackageReference>
	 <PackageReference Include="Unversioned" />
	</ItemGroup></Project>`)
	if m["Newtonsoft.Json"].Version != "12.0.3" || m["Serilog"].Spec != "[2.0,3.0)" || m["Unversioned"].Version != "" {
		t.Errorf("%v", m)
	}
	m, _ = depsOf(t, "packages.config", `<packages><package id="NUnit" version="3.13.3" targetFramework="net48"/></packages>`)
	if m["NUnit"].Version != "3.13.3" {
		t.Errorf("%v", m)
	}
}

func TestPythonLockfiles(t *testing.T) {
	m, _ := depsOf(t, "Pipfile.lock", `{"default":{"Requests":{"version":"==2.31.0"},"gitdep":{"git":"https://x"}},"develop":{"pytest":{"version":"==7.4.0"}}}`)
	if m["requests"].Version != "2.31.0" || m["pytest"].Version != "7.4.0" || len(m) != 2 {
		t.Errorf("%v", m)
	}
	m, _ = depsOf(t, "poetry.lock", `
[[package]]
name = "Certifi"
version = "2023.7.22"

[package.dependencies]
name = ">=1"

[[package]]
name = "internal-git"
version = "0.1.0"

[package.source]
type = "git"
url = "https://x"

[[package]]
name = "urllib3"
version = "2.0.4"
`)
	if m["certifi"].Version != "2023.7.22" || m["urllib3"].Version != "2.0.4" || len(m) != 2 {
		t.Errorf("%v", m)
	}
}

func TestDetectAndUnsupported(t *testing.T) {
	for _, f := range []string{"requirements.txt", "dev-requirements.txt", "requirements/prod.txt", `C:\x\package.json`, "My.CSProj", "go.mod", "pom.xml"} {
		if !Detect(f) {
			t.Errorf("%s should be detected", f)
		}
	}
	for _, f := range []string{"notes.txt", "build.gradle", "Cargo.toml"} {
		if Detect(f) {
			t.Errorf("%s should not be detected", f)
		}
	}
	if _, err := Parse("build.gradle", nil); err == nil || !strings.Contains(err.Error(), "supported") {
		t.Errorf("unsupported files must say what is supported: %v", err)
	}
	if _, err := Parse("package.json", []byte("{")); err == nil {
		t.Error("broken JSON must be an error")
	}
}

func TestExact(t *testing.T) {
	for v, want := range map[string]bool{
		"1.2.3": true, "v1.2.3": true, "1.0.0-beta.1": true, "2.18.4+echo.1": true,
		"^1.2": false, "~1.2": false, "1.x": false, "1.*": false, "latest": false, "": false, ">=1": false, "[1.0,2.0)": false,
	} {
		if got := exact(v); got != want {
			t.Errorf("exact(%q)=%v", v, got)
		}
	}
}

func TestSBOMAndListAndRead(t *testing.T) {
	r, err := ParseSBOM("bom.json", []byte(`{"bomFormat":"CycloneDX","components":[
	  {"purl":"pkg:npm/lodash@4.17.21"},{"purl":"pkg:npm/lodash@4.17.21"},{"purl":"pkg:deb/debian/curl@7"},{"purl":"pkg:pypi/Typing_Extensions@4.0"}]}`))
	if err != nil || len(r.Deps) != 2 || r.Deps[1].Name != "typing-extensions" || len(r.Warnings) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := ParseSBOM("x.json", []byte(`{"name":"not a bom"}`)); err == nil {
		t.Error("a JSON file that is not CycloneDX must be refused")
	}
	l, err := ParseList("list", []byte("# deps\nnpm/axios=1.6.7\nnpm/@babel/core\nmaven/org.a:b=2.0 # note\n"))
	if err != nil || len(l.Deps) != 3 || l.Deps[0].Version != "1.6.7" || l.Deps[1].Version != "" || l.Deps[1].Name != "@babel/core" || l.Deps[2].Name != "org.a:b" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := ParseList("list", []byte("axios\n")); err == nil {
		t.Error("a line without a source must be refused")
	}
	if _, err := Read("package.json", []byte(`{"dependencies":{"a":"1.0.0"}}`)); err != nil {
		t.Error(err)
	}
	if _, err := Read("bom.json", []byte(`{"bomFormat":"CycloneDX"}`)); err != nil {
		t.Error(err)
	}
	if _, err := Read("notes.md", nil); err == nil {
		t.Error("an unsupported file must be refused")
	}
}
