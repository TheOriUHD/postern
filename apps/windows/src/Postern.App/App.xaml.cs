using Microsoft.UI.Xaml;
using Postern.App.Services;

namespace Postern.App;

public partial class App : Application
{
    private MainWindow? _window;

    public App()
    {
        InitializeComponent();
        UnhandledException += (_, e) => Log.Info("unhandled: " + e.Exception);
        AppDomain.CurrentDomain.UnhandledException += (_, e) => Log.Info("unhandled (domain): " + e.ExceptionObject);
        TaskScheduler.UnobservedTaskException += (_, e) => Log.Info("unobserved task: " + e.Exception.GetBaseException().Message);
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        Log.Info($"--- Postern {typeof(App).Assembly.GetName().Version} starting ({Environment.OSVersion}, {(Environment.Is64BitProcess ? "64" : "32")}-bit)");
        try
        {
            _window = new MainWindow(DevOptions.Parse(Environment.GetCommandLineArgs()));
            _window.Activate();
            Log.Info("window shown");
        }
        catch (Exception e)
        {
            Log.Info("could not open the window: " + e);
            throw;
        }
    }
}
