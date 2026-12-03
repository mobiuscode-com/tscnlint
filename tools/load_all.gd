# Loads every .tscn/.tres below res:// and reports the ones Godot cannot load
# completely. Used by tools/crosscheck.sh:
#   godot --headless --path <project> --script tools/load_all.gd
extends SceneTree

func _initialize() -> void:
	var failed := 0
	for path in _collect("res://"):
		var res := ResourceLoader.load(path, "", ResourceLoader.CACHE_MODE_IGNORE)
		if res == null:
			print("TSCNLINT_LOADFAIL ", path)
			failed += 1
	print("TSCNLINT_DONE failed=", failed)
	quit(1 if failed > 0 else 0)

func _collect(dir: String) -> PackedStringArray:
	var out := PackedStringArray()
	for f in DirAccess.get_files_at(dir):
		if f.ends_with(".tscn") or f.ends_with(".tres"):
			out.append(dir.path_join(f))
	for d in DirAccess.get_directories_at(dir):
		if not d.begins_with("."):
			out.append_array(_collect(dir.path_join(d)))
	return out
