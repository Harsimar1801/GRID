#include <cstdlib>
#include <iostream>
#include <sstream>
#include <string>

int main() {
    const char *parameter = std::getenv("GRID_TASK_PARAMETER");
    const char *parents = std::getenv("GRID_TASK_PARENTS");
    if (!parameter || !parents) return 1;
    const auto value = std::stoll(parameter);
    auto result = value * value;
    std::istringstream inputs(parents);
    for (std::string item; std::getline(inputs, item, ','); ) {
        result += std::stoll(item);
    }
    std::cout << result << '\n';
}
