package payload

import (
    "encoding/hex"
    "encoding/json"
    "errors"
    "io"
    "io/fs"
    "os"
    "path/filepath"
    "strings"
    "time"
)

// Old receipts contain an archive digest different from the new one. Never
// load a DLL or start a program from the tree we are about to replace.
func installedTree(root string, foreign func(os.FileInfo) bool) bool {
    for _,key:=range []string{"",Marker,Uninstaller,"Privacier.exe","tsc-engine.exe","privacier-wfp.dll","version.txt"} {
        info,err:=os.Lstat(filepath.Join(root,key))
        if err!=nil || foreign(info) || info.Mode()&os.ModeSymlink!=0 {return false}
        if key=="" {
            if !info.IsDir(){return false}
        } else if !info.Mode().IsRegular() || info.Size()==0 || (key==Marker && info.Size()>4096){return false}
    }
    raw,err:=os.ReadFile(filepath.Join(root,Marker))
    var r Receipt
    if err!=nil || json.Unmarshal(raw,&r)!=nil || len(r.Archive)!=64{return false}
    if _,err=hex.DecodeString(r.Archive);err!=nil{return false}
    h,err:=Hash(filepath.Join(root,Uninstaller))
    return err==nil && h==r.Uninstaller
}

func copyState(root,next string, foreign func(os.FileInfo) bool) error {
    from, err := os.OpenRoot(root)
    if err != nil {return err}
    defer from.Close()
    to, err := os.OpenRoot(next)
    if err != nil {return err}
    defer to.Close()
    for _,key:=range []string{"settings.json","tunnel-guid.json","before-import.json","restored-python.json","tor-data","tor-node-data"} {
        if _,err:=from.Lstat(key);errors.Is(err,os.ErrNotExist){continue}else if err!=nil{return err}
        err:=fs.WalkDir(from.FS(),key,func(name string, entry fs.DirEntry, err error)error{
            if err!=nil{return err}
            rel,err:=filepath.Localize(name)
            if err!=nil||!filepath.IsLocal(rel){return os.ErrInvalid}
            info,err:=from.Lstat(rel)
            if err!=nil{return err}
            if foreign(info) || info.Mode()&os.ModeSymlink!=0 || (name==key && info.IsDir()!=strings.HasSuffix(key,"-data")){return os.ErrInvalid}
            if info.IsDir(){return to.Mkdir(rel,0700)}
            if !info.Mode().IsRegular(){return os.ErrInvalid}
            in,err:=from.Open(rel)
            if err!=nil{return err}
            defer in.Close()
            actual,err:=in.Stat()
            if err!=nil||!os.SameFile(info,actual)||!actual.Mode().IsRegular(){return os.ErrInvalid}
            out,err:=to.OpenFile(rel,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
            if err!=nil{return err}
            n,e:=io.Copy(out,in)
            closeErr:=out.Close()
            if e!=nil{return e}
            if n!=info.Size(){return io.ErrUnexpectedEOF}
            return closeErr
        })
        if err!=nil{return err}
    }
    return nil
}

// The caller holds the controller mutex throughout. Only the freshly
// extracted directory is disposable. Leave the old tree as a private backup.
func (m Manifest) Upgrade(archive,root,u string, secure func(string)error, foreign func(os.FileInfo)bool, guard func(string)(uint32,error), commit func()error) int {
    if !installedTree(root,foreign){return Integrity}
    work,err:=os.MkdirTemp(filepath.Dir(root),"Privacier-update-")
    if err!=nil{return Failure}
    defer os.RemoveAll(work)
    if secure(work)!=nil{return Failure}
    next:=filepath.Join(work,"next")
    if m.Install(archive,next,u,secure)!=nil{return Failure}
    inspect:=func()(uint32,error){return guard(next)}
    if code:=Status(root,inspect);code!=OK{return code}
    if copyState(root,next,foreign)!=nil{return Failure}
    if code:=Status(root,inspect);code!=OK{return code}
    backup:=root+".saved-"+time.Now().UTC().Format("20060102-150405.000000000")
    if _,err=os.Lstat(backup);!os.IsNotExist(err){return Failure}
    if os.Rename(root,backup)!=nil{return Failure}
    if os.Rename(next,root)!=nil{
        if os.Rename(backup,root)!=nil{return RestoreNeeded}
        return Failure
    }
    if commit()!=nil{
        if os.Rename(root,next)!=nil || os.Rename(backup,root)!=nil{return RestoreNeeded}
        return Failure
    }
    return OK
}

const RestoreNeeded = 23
