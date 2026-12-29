package payload

import (
    "encoding/json"
    "errors"
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func TestUpgradePreservesStateAndRollsBack(t *testing.T){
    for _,scenario:=range []string{"previous","same","registry","pending","guard","bad-receipt","bad-uninstaller","junction","unrelated","bad-archive"}{
        t.Run(scenario,func(t *testing.T){
            m,z,root,u:=testTree(t,"")
            check(t,m.Install(z,root,u,placeholder))
            oldReceipt,err:=m.Receipt(root)
            check(t,err)
            if scenario!="same"{
                oldReceipt.Archive=strings.Repeat("a",64)
                data,err:=json.Marshal(oldReceipt)
                check(t,err)
                check(t,os.WriteFile(filepath.Join(root,Marker),data,0600))
            }
            check(t,os.MkdirAll(filepath.Join(root,"tor-node-data","keys"),0700))
            for _,k:=range []string{"settings.json","tor-node-data/keys/identity","current-app.json","extra.txt","Privacier.exe"}{
                check(t,os.WriteFile(filepath.Join(root,k),[]byte("original"),0600))
            }
            expected:=OK
            switch scenario{
            case "pending":
                check(t,os.WriteFile(filepath.Join(root,"snapshot.json"),nil,0600))
                expected=Pending
            case "guard":expected=Pending
            case "registry","junction":expected=Failure
            case "unrelated":
                check(t,os.Remove(filepath.Join(root,Marker)))
                expected=Integrity
            case "bad-receipt","bad-uninstaller":
                key:=Marker
                if scenario=="bad-uninstaller"{key=Uninstaller}
                check(t,os.WriteFile(filepath.Join(root,key),[]byte("changed"),0600))
                expected=Integrity
            case "bad-archive":
                check(t,os.WriteFile(z,[]byte("bad"),0600))
                expected=Failure
            }
            checkGuard:=func(next string)(uint32,error){
                if next==root{t.Fatal("used old guard DLL")}
                if _,err:=m.Receipt(next);err!=nil{t.Fatal(err)}
                if scenario=="guard"{return 1,nil}
                return 0,nil
            }
            changed:=false
            commit:=func()error{
                changed=true
                if scenario=="registry"{return errors.New("access denied")}
                return nil
            }
            reject:=func(fi os.FileInfo)bool{return link(fi) || (scenario=="junction" && fi.Name()=="keys")}
            if code:=m.Upgrade(z,root,u,placeholder,reject,checkGuard,commit);code!=expected{t.Fatalf("code %d expected %d",code,expected)}
            if changed!=(expected==OK || scenario=="registry"){t.Fatal("wrong commit state")}
            for _,k:=range []string{"settings.json","tor-node-data/keys/identity"}{
                if b,e:=os.ReadFile(filepath.Join(root,k));e!=nil || string(b)!="original"{t.Fatal("lost state")}
            }
            files,err:=os.ReadDir(filepath.Dir(root))
            check(t,err)
            var backups []string
            for _,f:=range files{
                if strings.HasPrefix(f.Name(),"Privacier.saved-"){backups=append(backups,filepath.Join(filepath.Dir(root),f.Name()))}
                if strings.HasPrefix(f.Name(),"Privacier-update-"){t.Fatal("staging left over")}
            }
            original:=root
            if expected==OK{
                if len(backups)!=1{t.Fatal("missing backup")}
                original=backups[0]
                if _,err=m.Receipt(root);err!=nil{t.Fatal(err)}
                for _,name:=range []string{"current-app.json","extra.txt"}{
                    if _,err=os.Stat(filepath.Join(root,name));!os.IsNotExist(err){t.Fatal("stale file activated")}
                }
                if h,err:=Hash(filepath.Join(root,"Privacier.exe"));err!=nil || h!=m.Files["Privacier.exe"]{t.Fatal("missing new exe")}
            }else if len(backups)!=0{t.Fatal("old tree not restored")}
            for _,name:=range []string{"extra.txt","Privacier.exe","settings.json"}{
                if b,e:=os.ReadFile(filepath.Join(original,name));e!=nil || string(b)!="original"{t.Fatal("original lost")}
            }
        })
    }
}
