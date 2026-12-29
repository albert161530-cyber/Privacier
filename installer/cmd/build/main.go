// Run from the installer folder. Only the original portable ZIP is packaged.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"privacier/installer/payload"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
// The source catalog is plain data. Only trusted installer placeholders are allowed.
func writeSpanish(dest string) error {
    data,err:=os.ReadFile("locales/es.json")
    if err!=nil{return err}
    var messages map[string]string
    if err=json.Unmarshal(data,&messages); err!=nil{return err}
    var names []string
    for k:=range messages {names=append(names,k)}
    sort.Strings(names)
    var out strings.Builder
    out.WriteString("\ufeff")
    key:=regexp.MustCompile("^[A-Za-z]+$")
    for _,k:=range names {
        v:=messages[k]
        stripped:=strings.NewReplacer("$\\r","","$\\n","","${APPVER}","","$PROGRAMFILES64","","$INSTDIR","").Replace(v)
        if !key.MatchString(k) || strings.ContainsAny(stripped,"$\r\n\"\x00") {
            return fmt.Errorf("invalid installer message %s",k)
        }
        fmt.Fprintf(&out,"LangString %s ${LANG_SPANISH} \"%s\"\r\n",k,v)
    }
    return os.WriteFile(filepath.Join(dest,"Spanish.nsh"),[]byte(out.String()),0600)
}
func main() {
	dir, err := filepath.Abs("../dist")
	must(err)
	zip := filepath.Join(dir, "Privacier-Windows-x64.zip")
	m, err := payload.Inspect(zip)
	must(err)
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(m.Version) {
		must(fmt.Errorf("invalid version"))
	}
	contents, err := json.Marshal(m)
	must(err)
	dest := filepath.Join(dir, "setup")
	must(os.MkdirAll(dest, 0700))
	must(writeSpanish(dest))
	mf := filepath.Join(dest, "manifest.json")
	must(os.WriteFile(mf, contents, 0600))
	hash, err := payload.Hash(mf)
	must(err)
	flags := "-s -w -H=windowsgui -X main.manifestHash=" + hash
	build := exec.Command("go", "build", "-trimpath", "-ldflags", flags, "-o", filepath.Join(dest, "maint.exe"), "./cmd/maint")
	build.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	must(build.Run())
	compiler := os.Getenv("MAKENSIS")
	if compiler == "" {
		compiler, err = exec.LookPath("makensis")
		if err != nil && runtime.GOOS == "windows" {
			for _, key := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
				n := filepath.Join(os.Getenv(key), "NSIS", "makensis.exe")
				if _, e := os.Stat(n); e == nil {
					compiler = n
					break
				}
			}
		}
	}
	if compiler == "" {
		must(fmt.Errorf("install NSIS 3.11+ or set MAKENSIS to its compiler"))
	}
	def := "-D"
	if runtime.GOOS == "windows" {
		def = "/D"
	}
	args := []string{def + "APPVER=" + m.Version, def + fmt.Sprintf("SIZEKB=%d", (m.Size+1023)/1024+5000), "Privacier.nsi"}
	c := exec.Command(compiler, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	must(c.Run())
	file := filepath.Join(dir, "Privacier-Setup-x64.exe")
	sum, err := payload.Hash(file)
	must(err)
	must(os.WriteFile(file+".sha256", []byte(strings.ToUpper(sum)+"\r\n"), 0600))
	fmt.Printf("Privacier %s | %d verified files | %s\n", m.Version, len(m.Files), file)
}
