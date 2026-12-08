# The Shelly cuts AC at 04:01 and restores it at 04:03 on these dates.
{ ... }:

{
  systemd.timers.power-cycle = {
    description = "Shut down before the router plug cuts AC";
    wantedBy = [ "timers.target" ];
    timerConfig = {
      OnCalendar = "*-*-01,15 04:00:00";
      AccuracySec = "1s";
      Unit = "poweroff.target";
    };
  };
}
