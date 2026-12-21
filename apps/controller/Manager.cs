using System;
using System.IO;
using System.Linq;
using System.Net;
using System.Drawing;
using System.Diagnostics;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed class Manager : Form {
    readonly Label note=new Label(), state=new Label(), health=new Label();
    readonly ComboBox network=new ComboBox();
    readonly TextBox worker=new TextBox(), secret=new TextBox(), peer=new TextBox();
    readonly FlowLayoutPanel page=new FlowLayoutPanel();
    readonly Button create,prepare,start,stop,open,token,invite,cancel,revoke,check;
    readonly System.Windows.Forms.Timer hide=new System.Windows.Forms.Timer{Interval=30000};
    bool busy,running,inviting,closing;
    string host="",overlay="";
    Process engine;
    static readonly Color Ink=Color.FromArgb(19,34,63),Blue=Color.FromArgb(73,70,214);
    [STAThread] static void Main(){
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        bool first;
        using(var mutex=new Mutex(true,@"Local\GRID.Controller.Setup",out first)){
            if(!first){MessageBox.Show("GRID Controller is already open.");return;}
            Application.Run(new Manager());
        }
    }
    Label TextLine(string title,int size,int height,bool bold){
        return new Label{Text=title,Font=new Font("Segoe UI",size,bold?FontStyle.Bold:FontStyle.Regular),Width=684,Height=height,TextAlign=ContentAlignment.MiddleLeft,ForeColor=Ink,Margin=new Padding(0,3,0,1)};
    }
    Button Btn(string name,Action action,bool primary=false){
        var b=new Button{AutoSize=true,AutoSizeMode=AutoSizeMode.GrowAndShrink,Text=name,FlatStyle=FlatStyle.Flat,BackColor=primary?Blue:Color.White,ForeColor=primary?Color.White:Ink,Padding=new Padding(10,5,10,5),Margin=new Padding(0,1,8,1),Cursor=Cursors.Hand};
        b.FlatAppearance.BorderColor=primary?Blue:Color.FromArgb(210,216,230);
        b.Click+=(s,e)=>action();
        return b;
    }
    void Row(params Control[] controls){
        var line=new FlowLayoutPanel{Width=684,Height=45,Margin=new Padding(0,4,0,2),WrapContents=false};
        line.Controls.AddRange(controls);page.Controls.Add(line);
    }
    bool Yes(string msg){return MessageBox.Show(this,msg,"GRID Controller",MessageBoxButtons.YesNo,MessageBoxIcon.Question,MessageBoxDefaultButton.Button2)==DialogResult.Yes;}
    internal Manager(){
        Text="GRID Controller";Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath);
        Font=new Font("Segoe UI",10);ForeColor=Ink;BackColor=Color.FromArgb(246,248,253);
        AutoScaleMode=AutoScaleMode.Dpi;StartPosition=FormStartPosition.CenterScreen;
        ClientSize=new Size(758,800);MinimumSize=new Size(520,520);
        page.Dock=DockStyle.Fill;page.Padding=new Padding(28,16,16,16);page.AutoScroll=true;
        page.WrapContents=false;page.FlowDirection=FlowDirection.TopDown;Controls.Add(page);
        page.Controls.Add(TextLine("GRID    /    Controller",19,45,true));
        state=TextLine("Participation and startup are manual.",11,35,true);state.ForeColor=Blue;page.Controls.Add(state);
        note=TextLine("",10,52,false);note.BackColor=Color.White;note.Padding=new Padding(10,1,10,1);page.Controls.Add(note);
        page.Controls.Add(TextLine("01   Private network",12,33,true));
        network.DropDownStyle=ComboBoxStyle.DropDownList;network.Width=390;
        Row(network,create=Btn("Create profile and TLS",Create,true));
        page.Controls.Add(TextLine("Choose this computer, a trusted LAN or optional Tailscale.",10,27,false));
        Row(Btn("Check Tailscale",CheckTailscale));
        page.Controls.Add(TextLine("02   Dependencies",12,35,true));
        Row(check=Btn("Check services",Diagnostics),Btn("Docker setup guide",()=>Process.Start("https://docs.docker.com/desktop/setup/install/windows-install/")),prepare=Btn("Prepare services",Prepare));
        health=TextLine("Docker Desktop  /  Linux containers  /  Compose v2",10,44,false);page.Controls.Add(health);
        page.Controls.Add(TextLine("03   Controller and dashboard",12,35,true));
        Row(start=Btn("Start controller",Start,true),stop=Btn("Stop services",()=>Shutdown(false)),open=Btn("Open dashboard",()=>Process.Start("http://127.0.0.1:3000/")),token=Btn("Show token",ShowToken));
        page.Controls.Add(TextLine("Connect in Dashboard → Settings using the private operator token. Keep it on this PC.",10,32,false));
        page.Controls.Add(TextLine("04   Worker enrollment",12,36,true));
        page.Controls.Add(TextLine("Enter a unique worker ID. Share only the one-use code and controller address privately.",10,28,false));
        worker.Width=190;worker.MaxLength=64;worker.AccessibleName="Worker ID";
        Row(worker,invite=Btn("Invite worker",()=>Decision(false)),cancel=Btn("Cancel invitation",()=>Send("cancel")),revoke=Btn("Revoke worker",()=>Decision(true)));
        peer.Width=180;peer.MaxLength=15;peer.AccessibleName="Authorized worker Tailscale IPv4";
        var peerLabel=TextLine("Authorized worker Tailscale IPv4",10,32,false);
        peerLabel.Width=255;
        Row(peerLabel,peer);
        secret.ReadOnly=true;secret.Width=530;secret.AccessibleName="Private code or operator token";secret.Font=new Font("Consolas",10);
        Row(secret,Btn("Hide",Clear));
        Row(Btn("Backup and recovery guide",()=>Process.Start(Path.Combine(Profile.App,"Guide.txt"))),Btn("Refresh interfaces",()=>{if(!busy&&!running)RefreshProfile();}));
        hide.Tick+=(s,e)=>Clear();
        FormClosing+=(s,e)=>{
            if(closing)return;
            if(busy){e.Cancel=true;return;}
            if(engine!=null){e.Cancel=true;if(Yes("Stop this controller and its services before closing?"))Shutdown(true);}
        };
        Shown+=(s,e)=>{RefreshProfile();Diagnostics();};
    }
    void Clear(){secret.Clear();hide.Stop();}
    void UpdateButtons(){
        bool configured=host!=""&&network.SelectedIndex>=0;
        network.Enabled=host==""&&!busy;create.Enabled=network.Enabled&&network.Items.Count>0;
        check.Enabled=!busy;prepare.Enabled=configured&&!busy&&engine==null;
        start.Enabled=prepare.Enabled;stop.Enabled=!busy&&host!="";
        token.Enabled=open.Enabled=running&&!busy&&!inviting;
        invite.Enabled=revoke.Enabled=token.Enabled;worker.Enabled=invite.Enabled;
        peer.Parent.Visible=Profile.TailscaleAddress(host);
        peer.Enabled=invite.Enabled;
        cancel.Enabled=running&&inviting&&!busy;
        state.Text=host==""?"First launch   /   Sharing off":(running?"Online":"Stopped")+"   /   "+host+":55051";
    }
    void RefreshProfile(){
        try{
            host=Profile.Inspect(Profile.Home);
            network.Items.Clear();
            foreach(var item in Profile.Addresses(overlay))
                if(host==""||item.Key==host) network.Items.Add(item.Key+"   /   "+item.Value);
            if(network.Items.Count>0)network.SelectedIndex=0;
            note.Text=network.Items.Count==0?"Reconnect to the saved network. For an overlay profile, use Check Tailscale.":host==""?"Create a private profile first. Then prepare services and start the controller.":"Existing profile found. Prepare missing services or start with installed images.";
        }catch{host="";network.Items.Clear();note.Text="Profile unavailable. Check permissions and restore the complete original profile.";}
        UpdateButtons();
    }
    void CheckTailscale(){
        if(busy||inviting)return;
        string detected="";
        if(!running){overlay="";RefreshProfile();}
        Work("Checking the local Tailscale client…",()=>{detected=Profile.DetectTailscale();},()=>{
            overlay=detected;
            if(!running)RefreshProfile();
            note.Text="Tailscale IPv4 "+overlay+". Approve devices and scope port access in your tailnet.";
        });
    }
    async void Work(string message,Action operation,Action complete){
        if(busy)return;
        busy=true;UpdateButtons();note.Text=message;
        try{await Task.Run(operation);complete();}
        catch(InvalidOperationException e){note.Text=e.Message;}
        catch{note.Text="Operation failed. Check permissions, Docker Desktop and the installation.";}
        finally{busy=false;UpdateButtons();}
    }
    void Create(){
        var ip=network.Text.Split(' ')[0];
        string detail=Profile.TailscaleAddress(ip)?"\nAuthorize devices and restrict tailnet access to approved workers before startup.":"\nOnly start on a trusted network.";
        if(!Yes("Create private credentials and TLS for "+ip+"?"+detail+"\nExisting data will be retained."))return;
        Work("Creating a private profile…",()=>Profile.Create(Profile.Home,ip),RefreshProfile);
    }
    void Prepare(){
        if(!Yes("Allow Docker Compose to download missing PostgreSQL, Redis and SeaweedFS images and create the local service containers and volumes?"))return;
        Work("Preparing Docker services. Downloads can take several minutes.",()=>{
            Profile.CheckDocker();Profile.Compose("config -q");Profile.Compose("create --pull missing --no-build");
        },()=>{note.Text="Services prepared. Choose Start controller.";health.Text="Docker Linux and Compose are available.";});
    }
    static bool Probe(string url){
        try{
            var request=(HttpWebRequest)WebRequest.Create(url);request.Timeout=2500;request.AllowAutoRedirect=false;request.Proxy=null;
            using(var response=(HttpWebResponse)request.GetResponse())return response.StatusCode==HttpStatusCode.OK;
        }catch{return false;}
    }
    void Diagnostics(){
        string result="",previous=note.Text;
        Work("Checking local services…",()=>{
            Profile.CheckDocker();result="Docker Linux and Compose available.";
            if(host!=""){
                string services=Profile.Compose("ps --services --filter status=running");
                result+="  Running: "+String.Join(", ",services.Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries));
            }
            if(running)result+="\nAPI "+(Probe("http://127.0.0.1:55052/healthz")?"OK":"unreachable")+"   Database "+(Probe("http://127.0.0.1:55052/readyz")?"ready":"unavailable")+"   Dashboard "+(Probe("http://127.0.0.1:3000/")?"ready":"unavailable");
        },()=>{health.Text=result;note.Text=previous;if(running)Send("check");});
    }
    async void Start(){
        if(busy||engine!=null||!Yes("Start the local services and GRID at "+host+":55051?\nDatabase migrations run automatically. Back up existing data before upgrading."))return;
        busy=true;UpdateButtons();note.Text="Starting dependencies and checking service health…";
        try{
            string redis=await Task.Run(()=>{
                if(Profile.Inspect(Profile.Home)!=host||!Profile.Available(host))throw new InvalidOperationException("Reconnect to the saved network.");
                Profile.CheckDocker();
                Profile.Compose("up -d --wait --wait-timeout 310 --pull never --no-build");
                return Profile.RedisEndpoint(Profile.Compose("port redis 6379"));
            });
            using(var p=Profile.Child(Path.Combine(Profile.App,"controller.exe"),"--desktop",Profile.Home)){
                p.StartInfo.EnvironmentVariables["GRID_REDIS_ADDR"]=redis;
                p.Start();engine=p;p.BeginErrorReadLine();
                note.Text="Starting controller and dashboard…";
                string line;
                while((line=await p.StandardOutput.ReadLineAsync())!=null){
                    switch(line){
                        case "ready":running=true;busy=false;note.Text="Controller ready. Open the dashboard or invite a worker.";UpdateButtons();Diagnostics();break;
                        case "paired":FinishInvite("Certificate issued. Complete registration within ten minutes.");break;
                        case "closed":FinishInvite("Invitation closed, expired or declined. Check the worker ID and existing enrollment.");break;
                        case "port-busy":FinishInvite("Invitation port 55053 is busy.");break;
                        case "tailnet-unavailable":FinishInvite("Tailscale address unavailable. Reconnect to the saved tailnet.");break;
                        case "refused":FinishInvite("Request refused. Check worker identity, connectivity and prior enrollment.");break;
                        case "revoked":FinishInvite("Worker credential revoked.");break;
                        case "storage-ok":note.Text="Object storage ready. Use the dashboard to inspect workers.";break;
                        case "storage-error":note.Text="Object storage unavailable. Check the Docker objects service.";break;
                        default:if(line.StartsWith("invite ")&&line.Length==33){
                            secret.Text=line.Substring(7);note.Text="Private invitation for "+worker.Text+" expires in five minutes.";
                        }break;
                    }
                }
                await Task.Run(()=>p.WaitForExit());
                if(!stopping)note.Text="Controller exited. Check ports 3000, 55051, 55052, profile, certificates and database.";
            }
        }catch(InvalidOperationException e){note.Text=e.Message;}
        catch{note.Text="Start failed. Check Docker and the installed controller files.";}
        finally{engine=null;running=false;inviting=false;Clear();if(!stopping)busy=false;UpdateButtons();}
    }
    bool stopping;
    async void Shutdown(bool quit){
        if(busy||(!quit&&!Yes("Stop GRID and this profile's Docker services? Active work may need recovery. Volumes will be kept.")))return;
        busy=true;stopping=true;UpdateButtons();Clear();note.Text="Draining controller…";
        try{
            if(engine!=null){
                engine.StandardInput.Close();
                while(engine!=null) await Task.Delay(150);
            }
            await Task.Run(()=>Profile.Compose("stop --timeout 60"));
            health.Text="Services stopped. Profile and volumes retained.";note.Text="Start again whenever you are ready.";
        }catch{note.Text="Check Docker Desktop. Some services may still be running.";}
        finally{busy=false;stopping=false;UpdateButtons();if(quit){closing=true;Close();}}
    }
    void Send(string line){
        try{engine.StandardInput.WriteLine(line);engine.StandardInput.Flush();}
        catch{FinishInvite("Controller disconnected. Check service health.");}
    }
    void FinishInvite(string status){Clear();inviting=false;note.Text=status;UpdateButtons();}
    void Decision(bool retiring){
        string id=worker.Text;
        if(!System.Text.RegularExpressions.Regex.IsMatch(id,@"\A[A-Za-z0-9][A-Za-z0-9_.-]{0,63}\z")){
            note.Text="Use a worker ID such as laptop-2. Start with a letter or digit.";return;
        }
        string approved=peer.Text.Trim(),suffix="";
        if(!retiring&&Profile.TailscaleAddress(host)){
            if(!Profile.TailscaleAddress(approved)||approved==host){note.Text="Enter the approved remote worker's Tailscale IPv4.";return;}
            suffix=" "+approved;
        }
        string prompt=retiring?"Revoke access for "+id+"?":"Open one temporary invitation for "+id+" at "+host+" for five minutes?";
        if(suffix!="")prompt+="\nConfirm that your tailnet administrator authorized the worker at "+approved+".";
        if(!Yes(prompt))return;
        Clear();inviting=true;UpdateButtons();Send((retiring?"revoke ":"invite ")+id+suffix);
    }
    void ShowToken(){
        if(!Yes("Reveal the private operator token for 30 seconds? Keep it off screen shares and other devices."))return;
        try{Clear();secret.Text=File.ReadAllText(Path.Combine(Profile.Home,"certs","operator.token")).Trim();hide.Start();}
        catch{note.Text="Cannot read the operator token.";}
    }
}
