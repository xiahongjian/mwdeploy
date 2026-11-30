import glob
import os
import re

import yaml

base = "examples/plugins"
for plugin in ["redis", "mysql", "nginx", "rabbitmq", "elasticsearch"]:
    manifest = yaml.safe_load(open(os.path.join(base, plugin, "manifest.yaml"), encoding="utf-8"))
    topo_ports = {t["name"]: {p["name"] for p in t.get("ports", [])} for t in manifest["topologies"]}
    topo_steps = {t["name"]: t.get("steps", {}) for t in manifest["topologies"]}
    print(f"== {plugin} ports={topo_ports}")
    for topo, ports in topo_ports.items():
        for phase, path in topo_steps[topo].items():
            full = os.path.join(base, plugin, path)
            if not os.path.exists(full):
                print(f"  MISSING FILE {topo}/{phase} -> {path}")
                continue
            text = open(full, encoding="utf-8").read()
            refs = set(re.findall(r"cluster\.ports\.([A-Za-z]+)", text))
            missing = sorted(refs - ports)
            if missing:
                print(f"  {topo}/{phase} ({path}) 引用了未声明端口: {missing}")
