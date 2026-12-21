using System;
using System.IO;
using System.Linq;
using System.Net;
using System.Security.Cryptography;
internal static class ProfileTests {
    static void Expect(bool ok,[System.Runtime.CompilerServices.CallerLineNumber]int line=0){
        if(!ok)throw new Exception("Profile invariant failed on line "+line);
    }
    [STAThread] static void Main(){
        using(var form=new Manager()){
            form.CreateControl();
            Expect(form.Text=="GRID Controller"&&!form.Visible);
        }
        string root=Path.Combine(Path.GetTempPath(),"grid-profile-"+Guid.NewGuid().ToString("N"));
        string dir=Path.Combine(root,"controller");
        try {
            Expect(!Profile.Allowed(IPAddress.Parse("8.8.8.8")));
            Expect(!Profile.Allowed(IPAddress.Any));
            Expect(Profile.Allowed(IPAddress.Parse("192.168.1.15")));
            Expect(Profile.Allowed(IPAddress.Loopback));
            Expect(Profile.NetworkMode(IPAddress.Parse("100.64.1.2"),"false","true"));
            Expect(!Profile.NetworkMode(IPAddress.Parse("100.64.1.2"),"true","true"));
            Expect(!Profile.NetworkMode(IPAddress.Parse("192.168.1.2"),"false","true"));
            Expect(!Profile.TailscaleAddress("100.128.0.1"));
            Expect(!Profile.Addresses().ContainsKey("100.64.1.2"));
            Expect(Profile.Project(@"C:\Users\Test User\AppData\Local\GRID-LAN\controller")=="grid-lan-1c42866aafdd9e22");
            Expect(Profile.Inspect(dir)=="");
            Expect(Profile.RedisEndpoint("127.0.0.1:46379")=="127.0.0.1:46379");
            foreach(string binding in new[]{"0.0.0.0:46379","[::]:46379","127.0.0.1:0","127.0.0.1:65536","127.0.0.1:5\n"}) {
                bool invalid=false;
                try{Profile.RedisEndpoint(binding);}catch(InvalidOperationException){invalid=true;}
                Expect(invalid);
            }
            Profile.Create(dir,"127.0.0.1");
            Expect(Profile.Inspect(dir)=="127.0.0.1");
            var files=Directory.GetFiles(dir,"*",SearchOption.AllDirectories);
            var original=files.Select(File.ReadAllBytes).ToArray();
            bool denied=false;
            try{Profile.Create(dir,"127.0.0.1");}catch(InvalidOperationException){denied=true;}
            Expect(denied&&files.Length==6);
            for(int i=0;i<files.Length;i++)Expect(original[i].SequenceEqual(File.ReadAllBytes(files[i])));
            var keys=File.ReadAllLines(Path.Combine(dir,".env")).Where(x=>x.StartsWith("POSTGRES_PASSWORD=")||x.StartsWith("GRID_OBJECT_ACCESS=")||x.StartsWith("GRID_OBJECT_SECRET=")).Select(x=>x.Split('=')[1]).Distinct().ToArray();
            Expect(keys.Length==3&&keys.All(x=>x.Length==48));
            if(Environment.GetEnvironmentVariable("GRID_DIST_TEST_COMPOSE")=="1"){
                Profile.Run(Profile.Docker,"compose --env-file .env -f \""+Path.Combine(Profile.App,"compose.yaml")+"\" config -q",dir,30,"Generated Compose profile invalid");
                Console.WriteLine("PASS Compose configuration with generated profile");
            }
            File.Delete(Path.Combine(dir,"certs","operator.token"));
            denied=false;
            try{Profile.Create(dir,"127.0.0.1");}catch(InvalidOperationException){denied=true;}
            Expect(denied&&!File.Exists(Path.Combine(dir,"certs","operator.token")));
            Console.WriteLine("PASS local setup, address restrictions, independent secrets, upgrade identity and incomplete profile refusal");
        } finally{if(Directory.Exists(root))Directory.Delete(root,true);}
    }
}
