public final class Main {
    public static void main(String[] args) {
        long parameter = Long.parseLong(System.getenv("GRID_TASK_PARAMETER"));
        long result = parameter * parameter;
        String parents = System.getenv("GRID_TASK_PARENTS");
        if (!parents.isEmpty()) {
            for (String value : parents.split(",")) {
                result += Long.parseLong(value);
            }
        }
        System.out.println(result);
    }
}
