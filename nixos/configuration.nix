{ config, pkgs, ... }:

{
  imports = [ ./hardware-configuration.nix ./networking.nix ];

  boot.loader.grub.device = "/dev/sda";
  environment.systemPackages = with pkgs; [ wget vim htop ];

  ############################################################
  # Basic system identity
  ############################################################
  networking.hostName = "razcloud";
  networking.domain = "razzie.cloud";
  networking.nameservers = [ "1.1.1.1" "8.8.8.8" ];
  time.timeZone = "Europe/Budapest";
  console.keyMap = "hu";

  ############################################################
  # SSH: key-only, no root login, no password/KbdInteractive
  ############################################################
  services.openssh.enable = true;
  services.openssh.package =
    let
      # Follow stable OpenSSH fixes during automatic upgrades; advance before EOL.
      sshPkgs = import (builtins.fetchTarball
        "https://channels.nixos.org/nixos-26.11/nixexprs.tar.xz"
      ) {
        system = pkgs.stdenv.hostPlatform.system;
      };
    in
      sshPkgs.openssh;
  services.openssh.settings = {
    PermitRootLogin = "no";
    PasswordAuthentication = false;
    KbdInteractiveAuthentication = false;
    PubkeyAuthentication = true;
  };

  ############################################################
  # User: non-root with SSH key + sudo + docker
  ############################################################
  users.users.deploy = {
    isNormalUser = true;
    extraGroups = [ "wheel" "docker" ];
    openssh.authorizedKeys.keys = [
      "ssh-mldsa44-ed25519 AAAAE3NzaC1tbGRzYTQ0LWVkMjU1MTkAAAVAL0BvdB+lHgi0jNk/fxFFTQ5xTFiACpxP+RDWFIOAtzIcLjuhehh9wASv9o2FUEr0LHdiM9Z/YWvJpmA5YiF9loo+wMTdbVwkg9x6SfpJAeeJqm6KQqTfcKaYfJCVQcGqSeCIZRyv/T9FPsSlPOUlZd8aOYhnpGTCviSFb8Y4IJCVbJMoaNY0/vIgN0GzcmQZL2VgtPv4DcoXWSCXPWsDOu+x4XATIkqmdHcIx7d4J7adm0VxKUorn5fzENyWHdTt5qcUzHkdR8+L4pLGv+ptnpzIQ8YCm3h1koCW4Oxy3xC9CJs90o2IDzwmi8GKLMRh72TrzZyUsrDIJSUTIYYP5T1vqfUdGBZi5syJ5EWJocC3zHuVbxQNC2UtTVKGt64FXuvemNDEd+9CY0SDq/KEGxwiIg+paf/1nGHI3DUyXDWBE6mQZI6gm/G1xAnaguYITKz/BQ+YymAAxkzTaITy33lIiRaMW6RT3fQu9F1aOSiNgPLH5jFkLfncVcIEpauDpHhFwvnK/Qr0gUjbZq1IRqA57YF9XMcRuLrk5UXpYtxwX9lEpOogC1OMYhVWE4j6Fh6hrJg+aIxNbhRvK0/vlYlj9R8d5Z4o9Tu4hXpZNlZnGuHgdlxrNWP8p3kXS/iFN6RR3I/CxaRX8PCyW9/+8PnR7kgX1cpYSi0dzcF3sySfYpcwfWrxrSS+EHrdJu/Kz0Q/mzm5e0GkjP6MwTLJj7jdM/OBHhTigllETw9y2uzOzMrz1v/Qr4qHHriejnYd3RuR1mSL023hOuY09j1BwKbXPwAeJliBG57umlICU7vyzEPm+4xUE5rAYo4T5MjfTjwaRiG/0hLRIbuaallzgm1Qax75b/B/qhmYXur2ym9B2oHn/iMpQX34VjihDcg/A9hma7H8f0iRhsX5MM2PoJyrQLV/TyAK+/+I95Jzq0Q7fi7RLJ3Ks1mx8y8MA2YywGhhbR6Hpqy7k7cw4MUtRtihghGwVYJwk6CPA6e9OiwlyYqM853zv/XB3I2IUMUzjz9ANn3VHo7+pfwxf1OMFU+UACQiLbEOaepdX+kZf0WD/1IHZwsjUDhKlmGQQpqKNDtyExF1NJvp/q9wBjyKPScgzDwVRiL+LPpb4GXC2QDD0vU/LevN8aZf6VSFDumuT6RLpQS7xqZuPbFl/CeNa+3dCShikWyezSAAN6RX7bia2AxyDusG6zIHLu7RP+o+tTnHXQcxeMXIQYdzLsAaaLVvVFtA61MLOkz7dlmRGyQhzxocu5mR7eXiEA2TlCjGnRO7OZ9EXGotsiy+w8cgMqf9lce3E94FWfVmiGBU576mhbrclu7qtyyagyUQtXuxCZZl7LO/wSBcnycDWZXI3TCOgY/LR0zesOE7t+joOhKRcOFsQR2KPZrXjlGmydgejyl8qLDCm4ZhZfczEQdenhjKCg9rJWZoVwhqagGD9I4w4N4zyHlxVzlMyOiTTaApjzltL9eA6gb27ImYG17+sc5cWoh/xjLM34XsA0umLjlgHzwPRHvwXtVWeCiprGA78Qofbts165C9HlRRM41DlsbQFRqu0feK3Ba1/k/4z8Q5+gJsZEJs2XfoODiURGVSVOveKiefEnTL8XJM8hkk3JrqrG80HSQEoXDLR8zwGC92lN66PAZ0vQmzdT2lb7RkV9be6c6Q3QhhhePdsZ+1FcqPBhlZB6eIdouSRAgbytoYeTj3aN2QvVs8YkqkZld/j9+mEerfr6ykSctskMXA1wzq0OLGNQNvzgxr5ctXHY/b3lviCIy/+hPrjRG/a6dj"
    ];
  };
  security.sudo.wheelNeedsPassword = false;

  ############################################################
  # Docker
  ############################################################
  virtualisation.docker = {
    enable = true;
    enableOnBoot = true;
    #liveRestore = true; # doesn't work well with docker swarm
  };

  ############################################################
  # Firewall
  ############################################################
  networking.firewall = {
    enable = true;
    allowedTCPPorts = [ 22 80 443 ];
  };

  ############################################################
  # Unattended security upgrades & basic hardening
  ############################################################
  # security.apparmor.enable = true;    # if supported by your kernel
  services.fail2ban.enable = true;      # simple SSH brute-force protection
  system.autoUpgrade = {
    enable = true;
    allowReboot = false;
  };
  # Run the built-in nixos-upgrade timer hourly (change if you like)
  systemd.timers."nixos-upgrade".timerConfig = {
    OnCalendar = "hourly";
    Persistent = true;   # catch up if the system was down
  };
  # Reboot at 03:00 only if a new system generation is pending
  systemd.services."nixos-conditional-reboot" = {
    description = "Reboot only if a new NixOS generation is pending";
    serviceConfig.Type = "oneshot";
    script = ''
      set -eu
      booted="$(readlink -f /run/booted-system || true)"
      current="$(readlink -f /run/current-system || true)"
      if [ -z "$booted" ] || [ -z "$current" ]; then
        echo "Cannot determine generations; skipping reboot."
        exit 0
      fi
      if [ "$booted" != "$current" ]; then
        echo "New generation active but not booted; rebooting now."
        /run/current-system/systemd/bin/systemctl reboot
      else
        echo "No reboot needed."
      fi
    '';
  };
  systemd.timers."nixos-conditional-reboot" = {
    wantedBy = [ "timers.target" ];
    timerConfig = {
      OnCalendar = "03:00";
      Persistent = true;
    };
  };

  ############################################################
  # NixOS release compatibility (do not change lightly)
  ############################################################
  system.stateVersion = "25.05";  # set to the version used at first install
}
