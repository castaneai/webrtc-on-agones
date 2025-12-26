# webrtc-on-agones

A minimal example of running WebRTC servers on Kubernetes using Agones.

## Overview

This project demonstrates how to run a WebRTC server as an Agones GameServer. The main challenge with WebRTC on Kubernetes is that ICE candidates need to advertise the externally-reachable address, not the internal container address. Agones solves this by providing the node IP and dynamically allocated host port through its SDK.

The server uses ICE Lite mode with a custom UDPMux implementation that rewrites the local address to the external address provided by Agones.

## How it works

1. On startup, the server calls the Agones SDK to get the GameServer's external address (node IP and host port)
2. It creates a UDP listener on a fixed container port (7000)
3. A custom `AgonesUDPMux` wrapper advertises the external address instead of the internal one
4. The WebRTC peer connection uses ICE Lite, so it only needs to advertise a single host candidate
5. Clients connect through an HTTP signaling endpoint and establish a DataChannel

## Building and deploying

This project uses [ko](https://ko.build/) for building container images. Make sure you have ko installed and configured with a container registry.

```bash
# Deploy to a Kubernetes cluster with Agones installed
ko apply -f gameserver.yaml
```

After deployment, find the HTTP port:

```bash
kubectl get gameserver webrtc-example -o jsonpath='{.status.ports[?(@.name=="http")].port}'
```

Then access the web UI at `http://<node-ip>:<http-port>/`.
