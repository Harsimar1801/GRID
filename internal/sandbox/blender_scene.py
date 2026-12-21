"""Fixed, reviewed fixture scene for headless Blender rendering."""
import bpy
import math
import sys
from mathutils import Vector

start, end, width, height, samples, device, mode = sys.argv[sys.argv.index("--")+1:]
if mode == "approved":
    bpy.ops.wm.open_mainfile(filepath="/input/scene.blend", load_ui=False, use_scripts=False)
else:
    bpy.ops.wm.read_factory_settings(use_empty=True)
scene = bpy.context.scene
scene.render.engine = "CYCLES"
scene.cycles.samples = int(samples)
scene.cycles.use_denoising = False
scene.cycles.seed = 65
if device == "cuda":
    prefs = bpy.context.preferences.addons["cycles"].preferences
    prefs.compute_device_type = "CUDA"
    prefs.get_devices()
    gpu = [d for d in prefs.devices if d.type == "CUDA"]
    if len(gpu) != 1:
        raise ValueError("exactly one CUDA device required")
    for d in prefs.devices:
        d.use = d.type == "CUDA"
    scene.cycles.device = "GPU"
else:
    scene.cycles.device = "CPU"
scene.render.threads_mode = "FIXED"
scene.render.threads = 1
scene.render.resolution_x = int(width)
scene.render.resolution_y = int(height)
scene.render.resolution_percentage = 100
scene.render.image_settings.file_format = "PNG"
scene.render.image_settings.color_mode = "RGB"
scene.render.image_settings.color_depth = "8"
if mode == "fixture":
    scene.world = bpy.data.worlds.new("Ambient")
    scene.world.color = (0.10, 0.10, 0.10)

    bpy.ops.mesh.primitive_cube_add()
    cube = bpy.context.object
    cube.scale = (1.0, 0.55, 0.8)
    mat = bpy.data.materials.new("GRID green")
    mat.diffuse_color = (0.08, 0.76, 0.32, 1.0)
    cube.data.materials.append(mat)

    bpy.ops.object.camera_add(location=(4, -6, 4))
    camera = bpy.context.object
    camera.rotation_euler = (-camera.location).to_track_quat("-Z", "Y").to_euler()
    scene.camera = camera

    bpy.ops.object.light_add(type="AREA", location=(3, -4, 6))
    lamp = bpy.context.object
    lamp.rotation_euler = (Vector((0, 0, 0)) - lamp.location).to_track_quat("-Z", "Y").to_euler()
    lamp.data.energy = 725
    lamp.data.shape = "DISK"
    lamp.data.size = 5

for frame in range(int(start), int(end)):
    scene.frame_set(frame)
    if mode == "fixture":
        cube.rotation_euler = (0.18, 0.35, frame * math.pi / 12)
    scene.render.filepath = f"/output/frame-{frame:04d}.png"
    bpy.ops.render.render(write_still=True)
