#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
Meowl Build & Run Script
Manages building and running the Meowl proxy application across platforms.
Supports Linux (webkit2gtk 4.0 and 4.1), macOS, and Windows, with or without Wails CLI.
"""

import os
import sys
import shutil
import subprocess
import argparse
import platform
import json
from pathlib import Path

if sys.platform == "win32":
    import io
    sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8")


class MeowlBuilder:
    def __init__(self):
        self.project_root = Path(__file__).parent.resolve()
        self.frontend_dir = self.project_root / "frontend"
        self.backend_dir = self.project_root / "backend"
        self.wails_config = self.project_root / "wails.json"
        self.os_type = platform.system()

    def run_command(self, cmd, cwd=None, shell=None, env=None):
        """Execute a shell command and handle errors."""
        if shell is None:
            shell = self.os_type == "Windows"

        cmd_str = " ".join(cmd) if isinstance(cmd, list) else cmd
        print(f"▶ Running: {cmd_str}")
        try:
            run_env = os.environ.copy()
            if env:
                run_env.update(env)
            result = subprocess.run(
                cmd_str if shell else cmd,
                cwd=cwd or self.project_root,
                shell=shell,
                env=run_env,
                check=True,
            )
            return result.returncode == 0
        except subprocess.CalledProcessError as e:
            print(f"✗ Command failed with exit code {e.returncode}")
            return False
        except FileNotFoundError as e:
            print(f"✗ Command not found: {e}")
            return False

    def detect_linux_webkit_tag(self):
        """Detect whether Linux has webkit2gtk-4.1 instead of 4.0."""
        if self.os_type != "Linux":
            return None
        has_40 = subprocess.run(
            ["pkg-config", "--exists", "webkit2gtk-4.0"],
            capture_output=True,
        ).returncode == 0
        if has_40:
            return None
        has_41 = subprocess.run(
            ["pkg-config", "--exists", "webkit2gtk-4.1"],
            capture_output=True,
        ).returncode == 0
        if has_41:
            return "webkit2_41"
        return None

    def find_wails(self):
        """Locate the wails binary in PATH or GOPATH/bin."""
        wails = shutil.which("wails")
        if wails:
            return wails
        try:
            gopath = subprocess.check_output(["go", "env", "GOPATH"], text=True).strip()
            candidate = Path(gopath) / "bin" / ("wails.exe" if self.os_type == "Windows" else "wails")
            if candidate.exists():
                return str(candidate)
        except Exception:
            pass
        return None

    def check_dependencies(self):
        """Check if required tools are installed."""
        print("🔍 Checking dependencies...")

        deps = {
            "go": "Go",
            "node": "Node.js",
            "npm": "npm",
        }

        missing = []
        for cmd, name in deps.items():
            if shutil.which(cmd) is None:
                missing.append(name)
            else:
                print(f"  ✓ {name}")

        if missing:
            print(f"\n✗ Missing dependencies: {', '.join(missing)}")
            return False

        wails_bin = self.find_wails()
        if wails_bin:
            print(f"  ✓ Wails CLI ({wails_bin})")
        else:
            print("  ℹ Wails CLI not found; will use direct Go Wails build tags")

        if self.os_type == "Linux":
            tag = self.detect_linux_webkit_tag()
            if tag == "webkit2_41":
                print("  ✓ WebKit2GTK 4.1 detected (will pass -tags webkit2_41)")
            else:
                print("  ✓ WebKit2GTK 4.0 mode")

        print("✓ All dependencies found\n")
        return True

    def install_frontend_deps(self):
        """Install frontend dependencies."""
        print("📦 Installing frontend dependencies...")
        if not self.run_command("npm install", cwd=self.frontend_dir, shell=True):
            return False
        print("✓ Frontend dependencies installed\n")
        return True

    def build_frontend(self):
        """Build the frontend with Vite."""
        print("🏗️  Building frontend...")
        if not self.run_command("npm run build", cwd=self.frontend_dir, shell=True):
            return False
        print("✓ Frontend built\n")
        return True

    def _binary_path(self):
        if self.os_type == "Windows":
            return self.project_root / "build" / "bin" / "meowl.exe"
        if self.os_type == "Darwin":
            return self.project_root / "build" / "bin" / "meowl.app"
        return self.project_root / "build" / "bin" / "meowl"

    def build_backend(self, output_format="default"):
        """Build the desktop binary with Wails CLI or Go Wails production build tags."""
        print(f"🏗️  Building backend ({output_format})...")
        self._update_wails_config(output_format)

        webkit_tag = self.detect_linux_webkit_tag()
        wails_bin = self.find_wails()

        if wails_bin:
            cmd = [wails_bin, "build", "-s"]
            if webkit_tag:
                cmd.extend(["-tags", webkit_tag])
            if self.os_type == "Windows" and output_format == "exe":
                cmd.append("-nsis")
            elif self.os_type == "Darwin" and output_format == "dmg":
                cmd.append("-dmg")
            if not self.run_command(cmd, shell=False, env={"CGO_ENABLED": "1"}):
                return False
        else:
            out_dir = self.project_root / "build" / "bin"
            out_dir.mkdir(parents=True, exist_ok=True)
            out_file = out_dir / ("meowl.exe" if self.os_type == "Windows" else "meowl")
            tags = ["desktop", "production"]
            if webkit_tag:
                tags.append(webkit_tag)
            cmd = [
                "go", "build",
                "-tags", ",".join(tags),
                "-ldflags", "-s -w",
                "-o", str(out_file),
                ".",
            ]
            if not self.run_command(cmd, shell=False, env={"CGO_ENABLED": "1"}):
                return False

        print(f"✓ Backend built ({output_format})\n")
        return True

    def _update_wails_config(self, output_format):
        """Update wails.json with the appropriate output filename."""
        if not self.wails_config.exists():
            return
        with open(self.wails_config, "r", encoding="utf-8") as f:
            config = json.load(f)

        if output_format == "exe":
            config["outputfilename"] = "meowl.exe"
        elif output_format in ("deb", "rpm", "linux", "default"):
            config["outputfilename"] = "meowl.exe" if self.os_type == "Windows" else "meowl"
        elif output_format == "dmg":
            config["outputfilename"] = "meowl.dmg"
        elif output_format == "appimage":
            config["outputfilename"] = "meowl.AppImage"

        with open(self.wails_config, "w", encoding="utf-8") as f:
            json.dump(config, f, indent=4)

    def run_dev(self):
        """Run the application in development mode."""
        print("🚀 Starting development mode...\n")
        wails_bin = self.find_wails()
        webkit_tag = self.detect_linux_webkit_tag()

        if wails_bin:
            cmd = [wails_bin, "dev"]
            if webkit_tag:
                cmd.extend(["-tags", webkit_tag])
            return self.run_command(cmd, shell=False, env={"CGO_ENABLED": "1"})

        # Fallback: start Vite dev server + Go headless/desktop backend
        frontend_proc = subprocess.Popen(
            "npm run dev",
            cwd=self.frontend_dir,
            shell=True,
        )
        try:
            return self.run_built(headless=True)
        finally:
            frontend_proc.terminate()

    def run_built(self, headless=False):
        """Run the built application (building it first if missing)."""
        exe_path = self._binary_path()
        if not exe_path.exists():
            print(f"ℹ Built binary not found at {exe_path}, building now...")
            if not self.build_frontend():
                return False
            if not self.build_backend("default"):
                return False

        print(f"🚀 Running {exe_path}...\n")
        if self.os_type == "Darwin" and exe_path.suffix == ".app":
            return self.run_command(["open", str(exe_path)], shell=False)

        cmd = [str(exe_path)]
        if headless:
            cmd.append("--headless")
        return self.run_command(cmd, shell=False)

    def clean(self):
        """Clean compiled binary artifacts (preserving build/ metadata)."""
        print("🧹 Cleaning build/bin artifacts...")
        bin_dir = self.project_root / "build" / "bin"
        if bin_dir.exists():
            shutil.rmtree(bin_dir)
            print("✓ build/bin cleaned\n")
        else:
            print("  (No build/bin directory found)\n")

    def rebuild(self, output_format="default"):
        """Full rebuild: clean bin, install deps, build frontend, build backend."""
        print("=" * 60)
        print(f"🔨 FULL REBUILD ({output_format})")
        print("=" * 60 + "\n")

        if not self.check_dependencies():
            return False

        self.clean()

        if not (self.frontend_dir / "node_modules").exists():
            if not self.install_frontend_deps():
                return False

        if not self.build_frontend():
            return False

        if not self.build_backend(output_format):
            return False

        print("=" * 60)
        print("✓ BUILD COMPLETE")
        print("=" * 60 + "\n")
        return True


def main():
    parser = argparse.ArgumentParser(
        description="Meowl Build & Run Script",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""
Examples:
  python3 meowl.py                    # Run built app (builds automatically if needed)
  python3 meowl.py --dev              # Run in development mode
  python3 meowl.py --headless         # Run proxy + API without GUI window
  python3 meowl.py --rebuild          # Full rebuild for current OS
  python3 meowl.py --clean            # Clean compiled binaries
        """,
    )

    parser.add_argument("--rebuild", nargs="?", const="default", help="Perform full rebuild (exe, deb, rpm, dmg, appimage)")
    parser.add_argument("--run", action="store_true", help="Run the built application")
    parser.add_argument("--dev", action="store_true", help="Run in development mode")
    parser.add_argument("--headless", action="store_true", help="Run built app in headless mode (no GUI)")
    parser.add_argument("--clean", action="store_true", help="Clean compiled build artifacts")
    parser.add_argument("--frontend-only", action="store_true", help="Build frontend only")
    parser.add_argument("--backend-only", action="store_true", help="Build backend only")

    args = parser.parse_args()
    builder = MeowlBuilder()

    output_format = "default"
    if args.rebuild and args.rebuild != "default":
        output_format = args.rebuild
    elif args.rebuild == "default":
        if builder.os_type == "Windows":
            output_format = "exe"
        elif builder.os_type == "Darwin":
            output_format = "dmg"
        else:
            output_format = "linux"

    if args.clean:
        builder.clean()
    elif args.rebuild is not None:
        sys.exit(0 if builder.rebuild(output_format) else 1)
    elif args.dev:
        sys.exit(0 if builder.run_dev() else 1)
    elif args.frontend_only:
        ok = builder.check_dependencies() and builder.build_frontend()
        sys.exit(0 if ok else 1)
    elif args.backend_only:
        ok = builder.check_dependencies() and builder.build_backend(output_format)
        sys.exit(0 if ok else 1)
    else:
        sys.exit(0 if builder.run_built(headless=args.headless) else 1)


if __name__ == "__main__":
    main()
