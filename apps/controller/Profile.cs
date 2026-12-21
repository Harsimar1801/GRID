using System;
using System.IO;
using System.Text;
using System.Linq;
using System.Diagnostics;
using System.Security.Cryptography;
using System.Net;
using System.Net.NetworkInformation;
using System.Collections.Generic;
using System.Threading.Tasks;

internal static class Profile {
    internal static readonly string Home = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"GRID-LAN","controller");
    internal static readonly string App = AppDomain.CurrentDomain.BaseDirectory;
    internal static string Docker {
        get {
            string installed=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles),"Docker","Docker","resources","bin","docker.exe");
            if(File.Exists(installed)) return installed;
            foreach(string folder in Environment.GetEnvironmentVariable("PATH").Split(';')) {
                if(!Path.IsPathRooted(folder)) continue;
                string candidate=Path.Combine(folder,"docker.exe");
                if(File.Exists(candidate)) return candidate;
            }
            throw new InvalidOperationException("Docker CLI missing. Install Docker Desktop and reopen GRID.");
        }
    }
    static string Hex(byte[] bytes){return BitConverter.ToString(bytes).Replace("-","").ToLowerInvariant();}
    static string Secret(){
        byte[] b=new byte[24];
        using(var rng=RandomNumberGenerator.Create()) rng.GetBytes(b);
        return Hex(b);
    }
    internal static string Project(string path){
        using(var hash=SHA256.Create())
            return "grid-lan-"+Hex(hash.ComputeHash(Encoding.UTF8.GetBytes(Path.GetFullPath(path).ToLowerInvariant()))).Substring(0,16);
    }
    internal static bool Allowed(IPAddress ip){
        var b=ip.GetAddressBytes();
        return b.Length==4 && (ip.Equals(IPAddress.Loopback)||b[0]==10||(b[0]==172&&b[1]>=16&&b[1]<=31)||(b[0]==192&&b[1]==168));
    }
    internal static bool TailscaleAddress(string host){
        IPAddress ip;
        if(!IPAddress.TryParse(host,out ip)||ip.ToString()!=host)return false;
        byte[] bytes=ip.GetAddressBytes();
        return bytes.Length==4&&bytes[0]==100&&bytes[1]>=64&&bytes[1]<=127;
    }
    internal static string DetectTailscale(){
        string host=Run(Path.Combine(App,"grid-cert.exe"),"tailscale-status",App,5,
            "Tailscale unavailable. Check installation, sign-in, device approval and the local IPv4 interface.");
        if(!TailscaleAddress(host))throw new InvalidOperationException("Tailscale did not return an active IPv4.");
        return host;
    }
    internal static Dictionary<string,string> Addresses(string overlay=""){
        var result=new Dictionary<string,string>{{"127.0.0.1","This computer only"}};
        foreach(var nic in NetworkInterface.GetAllNetworkInterfaces()){
            if(nic.OperationalStatus!=OperationalStatus.Up) continue;
            foreach(var a in nic.GetIPProperties().UnicastAddresses)
                if(Allowed(a.Address)&&!IPAddress.IsLoopback(a.Address)) result[a.Address.ToString()]=nic.Name;
        }
        if(TailscaleAddress(overlay))result[overlay]="Tailscale (private)";
        return result;
    }
    internal static Process Child(string exe,string args,string dir){
        var start=new ProcessStartInfo(exe,args){
            UseShellExecute=false,CreateNoWindow=true,RedirectStandardInput=true,
            RedirectStandardOutput=true,RedirectStandardError=true,WorkingDirectory=dir
        };
        foreach(string key in start.EnvironmentVariables.Keys.Cast<string>().ToArray())
            if(new[]{"COMPOSE_","DOCKER_","POSTGRES_","GRID_","PGSERVICE","PGPASSWORD"}.Any(x=>key.StartsWith(x,StringComparison.OrdinalIgnoreCase)))
                start.EnvironmentVariables.Remove(key);
        return new Process{StartInfo=start};
    }
    // Drain both pipes concurrently. Never display raw subprocess diagnostics.
    internal static string Run(string exe,string args,string dir,int seconds,string failure){
        using(var p=Child(exe,args,dir)){
            p.Start(); p.StandardInput.Close();
            var stdout=p.StandardOutput.ReadToEndAsync();
            var stderr=p.StandardError.ReadToEndAsync();
            if(!p.WaitForExit(seconds*1000)){
                p.Kill();
                throw new InvalidOperationException("Operation timed out. "+failure);
            }
            Task.WaitAll(stdout,stderr);
            if(p.ExitCode!=0) throw new InvalidOperationException(failure);
            return stdout.Result.Trim();
        }
    }
    internal static string Inspect(string dir){
        if(!Directory.Exists(dir))return "";
        string env=Path.Combine(dir,".env");
        if(!File.Exists(env)&&!Directory.EnumerateFileSystemEntries(dir).Any())return "";
        if((File.GetAttributes(dir)&FileAttributes.ReparsePoint)!=0||!File.Exists(env))
            throw new InvalidOperationException("Incomplete or linked profile. Restore the original private folder.");
        var lines=File.ReadAllLines(env).Where(s=>s.Contains("=")).Select(s=>s.Split(new[]{'='},2)).ToDictionary(s=>s[0],s=>s[1]);
        string rpc,lan,overlay;
        if(!lines.TryGetValue("GRID_TAILSCALE_WORKERS",out overlay))overlay="false";
        IPAddress ip;
        if(!lines.TryGetValue("GRID_RPC_ADDR",out rpc)||!lines.TryGetValue("GRID_LAN_WORKERS",out lan)||
            !IPAddress.TryParse(rpc.Split(':')[0],out ip)||rpc!=ip.ToString()+":55051"||
            !NetworkMode(ip,lan,overlay)||lines["GRID_TLS_DIR"]!="certs"||lines["GRID_HTTP_ADDR"]!="127.0.0.1:55052")
            throw new InvalidOperationException("Unsupported profile. Use the original deployment or restore a compatible profile.");
        foreach(string file in new[]{"ca.pem","ca.key","controller.pem","controller.key","operator.token"})
            if(!File.Exists(Path.Combine(dir,"certs",file))) throw new InvalidOperationException("Incomplete certificates. Restore a backup of the original profile.");
        return ip.ToString();
    }
    internal static bool NetworkMode(IPAddress ip,string lan,string overlay){
        if(TailscaleAddress(ip.ToString()))return lan=="false"&&overlay=="true";
        return Allowed(ip)&&overlay=="false"&&lan==(IPAddress.IsLoopback(ip)?"false":"true");
    }
    internal static bool Available(string host){
        return TailscaleAddress(host)?DetectTailscale()==host:Addresses().ContainsKey(host);
    }
    internal static void Create(string dir,string host){
        if(!Available(host)) throw new InvalidOperationException("Select a current private interface.");
        if(Inspect(dir)!="") throw new InvalidOperationException("A profile already exists. Its identity has been preserved.");
        string parent=Path.GetDirectoryName(dir);
        Directory.CreateDirectory(parent);
        if((File.GetAttributes(parent)&FileAttributes.ReparsePoint)!=0) throw new InvalidOperationException("Use a private local profile directory.");
        string stage=Path.Combine(parent,"setup-"+Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(stage);
        try{
            bool overlay=TailscaleAddress(host),lan=host!="127.0.0.1"&&!overlay;
            Run(Path.Combine(App,"grid-cert.exe"),overlay?"init-tailscale "+host:lan?"init-lan "+host:"init",stage,30,"Certificate creation failed. Check the selected interface and private folder permissions.");
            Directory.Move(Path.Combine(stage,".grid"),Path.Combine(stage,"certs"));
            string pg=Secret();
            File.WriteAllLines(Path.Combine(stage,".env"),new[]{
                "POSTGRES_PASSWORD="+pg,"GRID_DATABASE_URL=postgres://grid:"+pg+"@127.0.0.1:55432/grid?sslmode=disable",
                "GRID_OBJECT_ADDR=127.0.0.1:59000",
                "GRID_OBJECT_ACCESS="+Secret(),"GRID_OBJECT_SECRET="+Secret(),"GRID_OBJECT_BUCKET=grid","GRID_OBJECT_TLS=false",
                "GRID_RPC_ADDR="+host+":55051","GRID_HTTP_ADDR=127.0.0.1:55052","GRID_LAN_WORKERS="+(lan?"true":"false"),
                "GRID_TAILSCALE_WORKERS="+(overlay?"true":"false"),
                "GRID_TLS_DIR=certs","GRID_LEASE_SECONDS=60","GRID_HEARTBEAT_INTERVAL=2s","GRID_HEARTBEAT_SUSPECT_AFTER=3",
                "GRID_HEARTBEAT_OFFLINE_AFTER=6","GRID_CHECKPOINT_RETENTION=24h","GRID_ELASTIC_ENABLED=true"
            },new UTF8Encoding(false));
            if(Inspect(stage)!=host)throw new InvalidOperationException("Profile verification failed.");
            if(Directory.Exists(dir))Directory.Delete(dir,false); // Empty initial directory only.
            Directory.Move(stage,dir);
        } finally {if(Directory.Exists(stage)) Directory.Delete(stage,true);}
    }
    static string LocalDocker(){
        string docker=Docker;
        var endpoint=Run(docker,"context inspect --format {{.Endpoints.docker.Host}}",App,15,"Check the local Docker Desktop context.");
        if(endpoint!="npipe:////./pipe/dockerDesktopLinuxEngine"&&endpoint!="npipe:////./pipe/docker_engine")
            throw new InvalidOperationException("Select the local Docker Desktop context. Remote Docker engines are unsupported.");
        return docker;
    }
    internal static void CheckDocker(){
        string docker=LocalDocker();
        if(Run(docker,"info --format {{.OSType}}",App,20,"Start Docker Desktop and wait for the Linux engine.")!="linux")
            throw new InvalidOperationException("Switch Docker Desktop to Linux containers.");
        Run(docker,"compose version",App,15,"Docker Compose v2 is required.");
    }
    internal static string RedisEndpoint(string binding){
        const string loopback="127.0.0.1:";
        int port;
        if(!binding.StartsWith(loopback,StringComparison.Ordinal)
            || !Int32.TryParse(binding.Substring(loopback.Length),System.Globalization.NumberStyles.None,
                System.Globalization.CultureInfo.InvariantCulture,out port)
            || port<1 || port>65535)
            throw new InvalidOperationException("Redis loopback binding unavailable. Check the local Compose services.");
        return loopback+port.ToString(System.Globalization.CultureInfo.InvariantCulture);
    }
    internal static string Compose(string action){
        return Run(LocalDocker(),"compose --project-name "+Project(Home)+" --env-file .env -f \""+Path.Combine(App,"compose.yaml")+"\" "+action,
            Home,600,"Compose failed. Check Docker Desktop, image availability, storage and ports 55432 and 59000.");
    }
}
