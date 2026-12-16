#!/bin/bash
set -euo pipefail
container=k8s-loonggpu-dra-driver
arch=loongarch64-linux-gnu
tar -C /usr -chf - include/{gbm.h,EGL,GLES2,KHR} lib/$arch/{libgbm,libEGL,libGLESv2}.so |
  docker exec -i -w /root/$container "$container" bash -ec '
    mkdir -p bin/sdk
    tar -xf - -C bin/sdk
    gcc -Wall -O2 -Ibin/sdk/include test/render.c -Lbin/sdk/lib/loongarch64-linux-gnu -Wl,--allow-shlib-undefined -lgbm -lEGL -lGLESv2 -o bin/render'
