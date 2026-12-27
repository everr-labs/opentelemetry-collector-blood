"""Writes app/cli/help_text.blood from the help and completion output of a reference collector.

Usage: helpgen.py PATH_TO_OTELCORECOL OUTPUT
"""
import subprocess
import sys

COMMANDS = {
    "ROOT": [], "VALIDATE": ["validate"], "PRINT_CONFIG": ["print-config"], "COMPONENTS": ["components"],
    "FEATUREGATE": ["featuregate"], "HELP": ["help"], "COMPLETION": ["completion"],
    "BASH": ["completion", "bash"], "ZSH": ["completion", "zsh"], "FISH": ["completion", "fish"],
    "POWERSHELL": ["completion", "powershell"],
}


def run(*args):
    return subprocess.run([sys.argv[1], *args], capture_output=True, text=True, check=True).stdout


def constant(name, text):
    assert '"###' not in text
    return f'const {name}: str = r###"{text}"###\n'


out = ["/// Help pages and completion scripts, as the command-line library behind the Go collector prints them.",
       "namespace otelcol.cli", ""]
for name, args in COMMANDS.items():
    out.append(constant(f"HELP_{name}", run(*args, "--help")))
for shell in ("bash", "zsh", "fish", "powershell"):
    out.append(constant(f"SCRIPT_{shell.upper()}", run("completion", shell)))
    out.append(constant(f"SCRIPT_{shell.upper()}_PLAIN", run("completion", shell, "--no-descriptions")))
with open(sys.argv[2], "w") as f:
    f.write("\n".join(out))
